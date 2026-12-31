package news

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hydrohq/hydrogo/internal/richtext"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/extension/v1"
	"github.com/hydrohq/hydrogo/internal/audit"
	"github.com/hydrohq/hydrogo/internal/cache"
	"github.com/hydrohq/hydrogo/internal/content"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/guards"
	"github.com/hydrohq/hydrogo/internal/i18n"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type Repository interface {
	CreateDraft(context.Context, database.Executor, Item) error
	UpdateDraft(context.Context, database.Executor, Item, int) error
	Schedule(context.Context, database.Executor, string, int, time.Time) (int64, error)
	PublishScheduled(context.Context, database.Executor, string, int64, time.Time) error
	PublishNow(context.Context, database.Executor, string, int) error
	Retract(context.Context, database.Executor, string, int) error
	Get(context.Context, database.Executor, string) (Item, error)
	GetPublishedByRoute(context.Context, database.Executor, string, string) (Item, error)
	ListScheduled(context.Context, database.Executor, time.Time) ([]Item, error)
}

type AuditWriter interface {
	Record(context.Context, database.Executor, string, string, string) error
}

type OutboxWriter interface {
	Enqueue(context.Context, database.Executor, string, string, string, int) error
}

type Service struct {
	Transactions     database.Transactor
	Repository       Repository
	Audit            AuditWriter
	Outbox           OutboxWriter
	SupportedLocales []string
	DefaultLocale    string
	Workflow         v1.EditorialWorkflow
	WorkflowRole     func(context.Context) string
	Realtime         interface {
		Publish(context.Context, realtime.Event) error
	}
	// PublicCache memoizes GetPublishedByRoute, the lookup every public
	// article read performs. It is cleared after any transition that can
	// change what is served at a route (publish, scheduled publish, retract).
	PublicCache interface {
		GetOrLoad(string, func() (Item, error)) (Item, error)
		GetOrLoadAtGeneration(string, uint64, func() (Item, error)) (Item, error)
		Clear()
		Stats() cache.Stats
	}
}

var ErrInvalidWorkflowTransition = errors.New("invalid editorial workflow transition")

func defaultEditorialWorkflow() v1.EditorialWorkflow {
	return v1.EditorialWorkflow{
		States: []v1.EditorialState{v1.EditorialDraft, v1.EditorialScheduled, v1.EditorialPublished, v1.EditorialRetracted},
		Transitions: map[v1.EditorialState][]v1.EditorialState{
			v1.EditorialDraft:     {v1.EditorialScheduled, v1.EditorialPublished},
			v1.EditorialScheduled: {v1.EditorialPublished, v1.EditorialDraft, v1.EditorialRetracted},
			v1.EditorialPublished: {v1.EditorialRetracted, v1.EditorialDraft},
			v1.EditorialRetracted: {v1.EditorialScheduled, v1.EditorialPublished},
		},
	}
}

func (s Service) editorialWorkflow() v1.EditorialWorkflow {
	if len(s.Workflow.States) == 0 {
		return defaultEditorialWorkflow()
	}
	return s.Workflow
}

func (s Service) validateTransition(ctx context.Context, tx database.Executor, id string, target v1.EditorialState) error {
	item, err := s.Repository.Get(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := v1.ValidateEditorialTransition(s.editorialWorkflow(), v1.EditorialState(item.Status), target); err != nil {
		return ErrInvalidWorkflowTransition
	}
	if s.WorkflowRole != nil && !s.editorialWorkflow().CanTransitionForRole(s.WorkflowRole(ctx), v1.EditorialState(item.Status), target) {
		return ErrInvalidWorkflowTransition
	}
	return nil
}

// CanTransition exposes the configured policy to module-owned presentation
// layers so they can hide unavailable actions without duplicating rules.
func (s Service) CanTransition(from Status, target v1.EditorialState) bool {
	return s.editorialWorkflow().CanTransition(v1.EditorialState(from), target)
}

func (s Service) CanTransitionForRole(role string, from Status, target v1.EditorialState) bool {
	return s.editorialWorkflow().CanTransitionForRole(role, v1.EditorialState(from), target)
}

// GetPublishedByRoute applies the configured exact → primary → default
// locale chain. It falls back only when a candidate has no published row.
func (s Service) GetPublishedByRoute(ctx context.Context, db database.Executor, locale, slug string) (Item, error) {
	if err := s.requireRepository(); err != nil {
		return Item{}, err
	}
	requested := strings.TrimSpace(locale)
	if requested == "" {
		return Item{}, ErrInvalidItem
	}
	locales := []string{requested}
	if len(s.SupportedLocales) > 0 {
		chain, err := i18n.LocaleFallbackChain(requested, s.SupportedLocales, s.DefaultLocale)
		if err != nil {
			return Item{}, ErrInvalidItem
		}
		locales = chain
	}
	tenantKey := ""
	if scope, tErr := tenant.FromContext(ctx); tErr == nil {
		tenantKey = scope.TenantID
	}
	for _, candidate := range locales {
		key := tenantKey + ":" + candidate + ":" + slug
		load := func() (Item, error) { return s.Repository.GetPublishedByRoute(ctx, db, candidate, slug) }
		var item Item
		var err error
		if s.PublicCache != nil {
			if generation, ok := cache.GenerationFromContext(ctx); ok {
				item, err = s.PublicCache.GetOrLoadAtGeneration(key, generation, load)
			} else {
				item, err = s.PublicCache.GetOrLoad(key, load)
			}
		} else {
			item, err = load()
		}
		if err == nil {
			return item, nil
		}
		if len(locales) == 1 || !errors.Is(err, sql.ErrNoRows) {
			return Item{}, err
		}
	}
	return Item{}, sql.ErrNoRows
}

func (s Service) requireRepository() error {
	if guards.IsNil(s.Repository) {
		return ErrRepositoryRequired
	}
	return nil
}

func (s Service) CreateDraft(ctx context.Context, item Item) error {
	if err := content.ValidateRichText(item.Body); err != nil {
		return ErrInvalidItem
	}
	item.Body = richtext.Clean(item.Body)
	if err := Canonicalize(&item); err != nil {
		return ErrInvalidItem
	}
	if err := Validate(item); err != nil {
		return err
	}
	if err := s.requireRepository(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.Repository.CreateDraft(ctx, tx, item); err != nil {
			return err
		}
		return s.events(ctx, tx, "news.created", item.ID, 1)
	})
	if err == nil {
		s.publishLive(ctx, "news:created", item.ID, 1)
	}
	return err
}

func (s Service) UpdateDraft(ctx context.Context, item Item, expectedVersion int) error {
	if err := content.ValidateRichText(item.Body); err != nil {
		return ErrInvalidItem
	}
	item.Body = richtext.Clean(item.Body)
	if err := Canonicalize(&item); err != nil {
		return ErrInvalidItem
	}
	if err := Validate(item); err != nil || expectedVersion <= 0 {
		return ErrInvalidItem
	}
	if err := s.requireRepository(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.Repository.UpdateDraft(ctx, tx, item, expectedVersion); err != nil {
			return err
		}
		return s.events(ctx, tx, "news.updated", item.ID, expectedVersion+1)
	})
	if errors.Is(err, ErrConflict) {
		return ErrConflict
	}
	if err == nil {
		s.publishLive(ctx, "news:updated", item.ID, expectedVersion+1)
	}
	return err
}

func (s Service) Schedule(ctx context.Context, id string, expectedVersion int, at time.Time) error {
	if strings.TrimSpace(id) == "" || expectedVersion <= 0 || at.IsZero() {
		return ErrInvalidItem
	}
	if err := s.requireRepository(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.validateTransition(ctx, tx, id, v1.EditorialScheduled); err != nil {
			return err
		}
		generation, err := s.Repository.Schedule(ctx, tx, id, expectedVersion, at.UTC())
		if err != nil {
			return err
		}
		return s.events(ctx, tx, "news.scheduled", id, int(generation))
	})
	if err == nil {
		s.publishLive(ctx, "news:scheduled", id, expectedVersion+1)
	}
	return err
}

func (s Service) RunScheduled(ctx context.Context, id string, generation int64, now time.Time) error {
	if strings.TrimSpace(id) == "" || generation <= 0 {
		return ErrScheduleStale
	}
	if err := s.requireRepository(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.validateTransition(ctx, tx, id, v1.EditorialPublished); err != nil {
			return err
		}
		if err := s.Repository.PublishScheduled(ctx, tx, id, generation, now.UTC()); err != nil {
			return err
		}
		return s.events(ctx, tx, "news.published", id, int(generation))
	})
	if err == nil {
		s.clearPublicCache()
		s.publishLive(ctx, "news:published", id, int(generation))
	}
	return err
}

func (s Service) Publish(ctx context.Context, id string, expectedVersion int) error {
	if err := s.requireRepository(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.validateTransition(ctx, tx, id, v1.EditorialPublished); err != nil {
			return err
		}
		if err := s.Repository.PublishNow(ctx, tx, id, expectedVersion); err != nil {
			return err
		}
		return s.events(ctx, tx, "news.published", id, expectedVersion)
	})
	if err == nil {
		s.clearPublicCache()
		s.publishLive(ctx, "news:published", id, expectedVersion)
	}
	return err
}

func (s Service) Retract(ctx context.Context, id string, expectedVersion int) error {
	if err := s.requireRepository(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.validateTransition(ctx, tx, id, v1.EditorialRetracted); err != nil {
			return err
		}
		if err := s.Repository.Retract(ctx, tx, id, expectedVersion); err != nil {
			return err
		}
		return s.events(ctx, tx, "news.retracted", id, expectedVersion)
	})
	if err == nil {
		s.clearPublicCache()
		s.publishLive(ctx, "news:retracted", id, expectedVersion)
	}
	return err
}

func (s Service) clearPublicCache() {
	if s.PublicCache != nil {
		s.PublicCache.Clear()
	}
}

func (s Service) publishLive(ctx context.Context, topic, id string, version int) {
	if s.Realtime == nil {
		return
	}
	data, _ := json.Marshal(struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}{id, version})
	_ = s.Realtime.Publish(ctx, realtime.Event{ID: fmt.Sprintf("%s:%s:%d", topic, id, version), Topic: topic, Data: data})
}

func (s Service) events(ctx context.Context, tx database.Executor, action, id string, version int) error {
	if s.Audit != nil {
		before := version - 1
		if before < 0 {
			before = 0
		}
		if err := audit.RecordVersion(ctx, tx, s.Audit, fmt.Sprintf("news-audit-%s-%s-%d", action, id, version), action, id, before, version); err != nil {
			return err
		}
	}
	if s.Outbox != nil {
		return s.Outbox.Enqueue(ctx, tx, fmt.Sprintf("news-outbox-%s-%s-%d", action, id, version), action, id, 1)
	}
	return nil
}
