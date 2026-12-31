package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/audit"
	"github.com/hydrohq/hydrogo/internal/cache"
	"github.com/hydrohq/hydrogo/internal/canonical"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/guards"
	"github.com/hydrohq/hydrogo/internal/i18n"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/modules/pages"
)

var (
	ErrInvalidPage        = errors.New("invalid page")
	ErrConflict           = pages.ErrConflict
	ErrDependencyRequired = errors.New("page service dependency is required")
)

type ContentRepository interface {
	GetContent(context.Context, database.Executor, string) (pages.Page, error)
	GetPublishedByRoute(context.Context, database.Executor, string, string) (pages.Page, error)
	ListPublished(context.Context, database.Executor, string, int) ([]pages.Page, error)
	CreateDraftContent(context.Context, database.Executor, pages.Page) error
	UpdateDraftContent(context.Context, database.Executor, pages.Page, int) error
	Publish(context.Context, database.Executor, string, int) error
}

// ListPublished exposes a bounded, locale-scoped public projection for
// headless discovery surfaces. It never reads draft fields or revisions.
func (s ContentService) ListPublished(ctx context.Context, db database.Executor, locale string, limit int) ([]pages.Page, error) {
	if guards.IsNil(s.Pages) {
		return nil, ErrDependencyRequired
	}
	locale = canonical.Locale(locale)
	if locale == "" || limit < 1 || limit > 100 {
		return nil, ErrInvalidPage
	}
	return s.Pages.ListPublished(ctx, db, locale, limit)
}

func (s ContentService) Related(ctx context.Context, db database.Executor, current pages.Page, limit int) ([]pages.Page, error) {
	if guards.IsNil(s.Pages) {
		return nil, ErrDependencyRequired
	}
	if limit < 1 || limit > 10 || current.ID == "" || current.Locale == "" {
		return nil, ErrInvalidPage
	}
	if repository, ok := s.Pages.(interface {
		ListRelatedPublished(context.Context, database.Executor, string, string, int) ([]pages.Page, error)
	}); ok {
		return repository.ListRelatedPublished(ctx, db, current.ID, canonical.Locale(current.Locale), limit)
	}
	return nil, ErrDependencyRequired
}

func (s ContentService) Get(ctx context.Context, db database.Executor, pageID string) (pages.Page, error) {
	if strings.TrimSpace(pageID) == "" {
		return pages.Page{}, ErrInvalidPage
	}
	if guards.IsNil(s.Pages) {
		return pages.Page{}, ErrDependencyRequired
	}
	return s.Pages.GetContent(ctx, db, pageID)
}

// PublishedSlug returns the route that was last published, even when the
// current draft has changed its locale or slug.
func (s ContentService) PublishedSlug(ctx context.Context, db database.Executor, pageID string) (string, string, error) {
	page, err := s.Get(ctx, db, pageID)
	if err != nil {
		return "", "", err
	}
	if page.PublishedRevision == nil {
		return "", "", nil
	}
	reader, ok := s.Pages.(interface {
		GetRevisionSlug(context.Context, database.Executor, string, int) (string, string, error)
	})
	if !ok {
		return "", "", ErrDependencyRequired
	}
	return reader.GetRevisionSlug(ctx, db, pageID, *page.PublishedRevision)
}

type ContentService struct {
	Transactions Transactions
	Pages        ContentRepository
	Audit        AuditWriter
	Outbox       OutboxWriter
	PublicCache  interface {
		GetOrLoad(string, func() (pages.Page, error)) (pages.Page, error)
		GetOrLoadAtGeneration(string, uint64, func() (pages.Page, error)) (pages.Page, error)
		Clear()
		Stats() cache.Stats
	}
	PublicRoutePurge func(locale, slug string)
	Sanitize         func(string) string
	// SupportedLocales and DefaultLocale enable an opt-in, deterministic
	// public lookup fallback. An empty SupportedLocales preserves exact-only
	// behavior for deployments that do not configure i18n.
	SupportedLocales []string
	DefaultLocale    string
	Realtime         interface {
		Publish(context.Context, realtime.Event) error
	}
}

func (s ContentService) GetPublished(ctx context.Context, db database.Executor, locale, slug string) (pages.Page, error) {
	if guards.IsNil(s.Pages) {
		return pages.Page{}, ErrDependencyRequired
	}
	normalLocale := canonical.Locale(locale)
	normalSlug, err := canonical.Path(slug)
	if err != nil || normalLocale == "" || normalSlug == "" {
		return pages.Page{}, ErrInvalidPage
	}
	locales := []string{normalLocale}
	if len(s.SupportedLocales) > 0 {
		chain, fallbackErr := i18n.LocaleFallbackChain(normalLocale, s.SupportedLocales, s.DefaultLocale)
		if fallbackErr != nil {
			return pages.Page{}, ErrInvalidPage
		}
		locales = chain
	}
	tenantKey := ""
	if scope, tErr := tenant.FromContext(ctx); tErr == nil {
		tenantKey = scope.TenantID
	}
	for _, locale := range locales {
		key := tenantKey + ":" + locale + ":" + normalSlug
		load := func() (pages.Page, error) {
			return s.Pages.GetPublishedByRoute(ctx, db, locale, normalSlug)
		}
		var page pages.Page
		var err error
		if s.PublicCache != nil {
			if generation, ok := cache.GenerationFromContext(ctx); ok {
				page, err = s.PublicCache.GetOrLoadAtGeneration(key, generation, load)
			} else {
				page, err = s.PublicCache.GetOrLoad(key, load)
			}
		} else {
			page, err = load()
		}
		if err == nil {
			return page, nil
		}
		if len(locales) == 1 || !errors.Is(err, sql.ErrNoRows) {
			return pages.Page{}, err
		}
	}
	return pages.Page{}, sql.ErrNoRows
}

func (s ContentService) CreateDraft(ctx context.Context, page pages.Page) error {
	if s.Sanitize != nil {
		page.Body = s.Sanitize(page.Body)
	}
	if err := pages.ValidateBlocks(page.Blocks); err != nil {
		return ErrInvalidPage
	}
	if err := validatePage(&page); err != nil {
		return err
	}
	if err := s.requireMutationDependencies(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.Pages.CreateDraftContent(ctx, tx, page); err != nil {
			return err
		}
		if err := audit.RecordVersion(ctx, tx, s.Audit, "audit-"+page.ID, "page.created", page.ID, 0, 1); err != nil {
			return err
		}
		return s.Outbox.Enqueue(ctx, tx, "outbox-"+page.ID, "page.created", page.ID, 1)
	})
	if err == nil {
		s.publishEvent(ctx, page.ID, "created", 1)
	}
	return err
}

func (s ContentService) UpdateDraft(ctx context.Context, page pages.Page, expectedVersion int) error {
	if s.Sanitize != nil {
		page.Body = s.Sanitize(page.Body)
	}
	if err := pages.ValidateBlocks(page.Blocks); err != nil {
		return ErrInvalidPage
	}
	if err := validatePage(&page); err != nil {
		return err
	}
	if err := s.requireMutationDependencies(); err != nil {
		return err
	}
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		if err := s.Pages.UpdateDraftContent(ctx, tx, page, expectedVersion); err != nil {
			return err
		}
		if err := audit.RecordVersion(ctx, tx, s.Audit, "audit-update-"+page.ID+"-"+fmt.Sprint(expectedVersion+1), "page.updated", page.ID, expectedVersion, expectedVersion+1); err != nil {
			return err
		}
		return s.Outbox.Enqueue(ctx, tx, "outbox-update-"+page.ID+"-"+fmt.Sprint(expectedVersion+1), "page.updated", page.ID, 1)
	})
	if errors.Is(err, pages.ErrConflict) {
		return ErrConflict
	}
	if err == nil {
		s.publishEvent(ctx, page.ID, "updated", expectedVersion+1)
	}
	return err
}

func (s ContentService) Publish(ctx context.Context, pageID string, expectedVersion int) error {
	if strings.TrimSpace(pageID) == "" || expectedVersion <= 0 {
		return ErrInvalidPage
	}
	if err := s.requireMutationDependencies(); err != nil {
		return err
	}
	oldLocale, oldSlug, newLocale, newSlug := "", "", "", ""
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		page, err := s.Pages.GetContent(ctx, tx, pageID)
		if err != nil {
			return err
		}
		newLocale, newSlug = page.Locale, page.Slug
		if page.PublishedRevision != nil {
			if reader, ok := s.Pages.(interface {
				GetRevisionSlug(context.Context, database.Executor, string, int) (string, string, error)
			}); ok {
				oldLocale, oldSlug, err = reader.GetRevisionSlug(ctx, tx, pageID, *page.PublishedRevision)
				if err != nil {
					return err
				}
			}
		}
		if err := s.Pages.Publish(ctx, tx, pageID, expectedVersion); err != nil {
			return err
		}
		if err := audit.RecordVersion(ctx, tx, s.Audit, "audit-publish-"+pageID+"-"+fmt.Sprint(expectedVersion+1), "page.published", pageID, expectedVersion, expectedVersion+1); err != nil {
			return err
		}
		if err := s.Outbox.Enqueue(ctx, tx, "outbox-publish-"+pageID+"-"+fmt.Sprint(expectedVersion+1), "page.published", pageID, 1); err != nil {
			return err
		}
		return nil
	})
	if err == nil && s.PublicCache != nil {
		// Invalidate only after the publication transaction commits. Clearing
		// inside the transaction can create a refill race for rolled-back data.
		s.PublicCache.Clear()
	}
	if err == nil && s.PublicRoutePurge != nil {
		for _, route := range [][2]string{{oldLocale, oldSlug}, {newLocale, newSlug}} {
			if route[0] != "" && route[1] != "" {
				s.PublicRoutePurge(route[0], route[1])
			}
		}
	}
	if err == nil {
		s.publishEvent(ctx, pageID, "published", expectedVersion+1)
	}
	return err
}

// Retract unpublishes a live page back to draft by clearing its published
// projection and invalidating caches after commit.
func (s ContentService) Retract(ctx context.Context, pageID string, expectedVersion int) error {
	if strings.TrimSpace(pageID) == "" || expectedVersion <= 0 {
		return ErrInvalidPage
	}
	if err := s.requireMutationDependencies(); err != nil {
		return err
	}
	retractor, ok := s.Pages.(interface {
		Retract(context.Context, database.Executor, string, int) error
	})
	if !ok {
		return ErrDependencyRequired
	}
	oldLocale, oldSlug := "", ""
	err := s.Transactions.Within(ctx, func(tx database.Executor) error {
		page, err := s.Pages.GetContent(ctx, tx, pageID)
		if err != nil {
			return err
		}
		if page.PublishedRevision != nil {
			if reader, ok := s.Pages.(interface {
				GetRevisionSlug(context.Context, database.Executor, string, int) (string, string, error)
			}); ok {
				oldLocale, oldSlug, err = reader.GetRevisionSlug(ctx, tx, pageID, *page.PublishedRevision)
				if err != nil {
					return err
				}
			}
		}
		if err := retractor.Retract(ctx, tx, pageID, expectedVersion); err != nil {
			return err
		}
		if err := audit.RecordVersion(ctx, tx, s.Audit, "audit-retract-"+pageID+"-"+fmt.Sprint(expectedVersion+1), "page.retracted", pageID, expectedVersion, expectedVersion+1); err != nil {
			return err
		}
		return s.Outbox.Enqueue(ctx, tx, "outbox-retract-"+pageID+"-"+fmt.Sprint(expectedVersion+1), "page.retracted", pageID, 1)
	})
	if errors.Is(err, pages.ErrConflict) {
		return ErrConflict
	}
	if err == nil && s.PublicCache != nil {
		s.PublicCache.Clear()
	}
	if err == nil && s.PublicRoutePurge != nil && oldLocale != "" && oldSlug != "" {
		s.PublicRoutePurge(oldLocale, oldSlug)
	}
	if err == nil {
		s.publishEvent(ctx, pageID, "retracted", expectedVersion+1)
	}
	return err
}

func (s ContentService) publishEvent(ctx context.Context, id, action string, version int) {
	if s.Realtime == nil {
		return
	}
	data, _ := json.Marshal(struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}{id, version})
	_ = s.Realtime.Publish(ctx, realtime.Event{ID: "page:" + id + ":" + action + ":" + fmt.Sprint(version), Topic: "pages:" + action, Data: data})
}

func (s ContentService) requireMutationDependencies() error {
	if guards.IsNil(s.Transactions) || guards.IsNil(s.Pages) || guards.IsNil(s.Audit) || guards.IsNil(s.Outbox) {
		return ErrDependencyRequired
	}
	return nil
}

func validatePage(page *pages.Page) error {
	page.Locale = canonical.Locale(page.Locale)
	page.Slug = canonical.Slugify(page.Slug)
	if page.Slug == "" {
		page.Slug = canonical.Slugify(page.Title)
	}
	page.Title = strings.TrimSpace(page.Title)
	page.Tags = normalizePageTags(page.Tags)
	if page.ID == "" || len(page.ID) > 128 || page.Locale == "" || len(page.Locale) > 16 || page.Slug == "" || len(page.Slug) > 256 || page.Title == "" || len(page.Title) > 256 || len(page.Body) > 1<<20 {
		return ErrInvalidPage
	}
	if page.Status == "" {
		page.Status = pages.StatusDraft
	}
	if page.Status != pages.StatusDraft {
		return ErrInvalidPage
	}
	return nil
}

func normalizePageTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	result := make([]string, 0, min(len(tags), 50))
	for _, tag := range tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || len(tag) > 64 {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
		if len(result) == 50 {
			break
		}
	}
	return result
}
