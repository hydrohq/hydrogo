package workflows

import (
	"context"
	"errors"
	"time"
)

var (
	ErrDefinitionNotFound        = errors.New("workflow definition not found")
	ErrDefinitionConflict        = errors.New("workflow definition already exists")
	ErrDefinitionVersionConflict = errors.New("workflow definition version conflict")
	ErrDefinitionNotPublished    = errors.New("workflow must be published before enabling")
	ErrDefinitionReadOnly        = errors.New("YAML-defined workflow is read-only")
	ErrDefinitionDisabled        = errors.New("workflow is disabled")
)

// StoredDefinition represents one UI/API-authored workflow definition persisted in SQL.
type StoredDefinition struct {
	ID               string      `json:"id"`
	TenantID         string      `json:"tenant_id,omitempty"`
	Name             string      `json:"name"`
	Description      string      `json:"description,omitempty"`
	Enabled          bool        `json:"enabled"`
	Draft            Definition  `json:"draft"`
	Published        *Definition `json:"published,omitempty"`
	DraftVersion     int         `json:"draft_version"`
	PublishedVersion int         `json:"published_version"`
	UpdatedBy        string      `json:"updated_by,omitempty"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
	PublishedAt      *time.Time  `json:"published_at,omitempty"`
}

// HasUnpublishedChanges reports whether the draft differs from the latest published snapshot.
func (s StoredDefinition) HasUnpublishedChanges() bool {
	if s.Published == nil || s.PublishedVersion == 0 {
		return true
	}
	return s.PublishedAt == nil || s.UpdatedAt.After(*s.PublishedAt)
}

// DefinitionVersion records one immutable published snapshot of a StoredDefinition.
type DefinitionVersion struct {
	ID          string     `json:"id"`
	TenantID    string     `json:"tenant_id,omitempty"`
	WorkflowID  string     `json:"workflow_id"`
	Version     int        `json:"version"`
	Definition  Definition `json:"definition"`
	PublishedBy string     `json:"published_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// DefinitionStore persists draft/published workflow graphs and version history per tenant.
type DefinitionStore interface {
	ListDefinitions(ctx context.Context) ([]StoredDefinition, error)
	ListPublishedDefinitions(ctx context.Context) ([]Definition, error)
	GetDefinition(ctx context.Context, id string) (StoredDefinition, error)
	GetPublishedDefinition(ctx context.Context, id string) (Definition, bool, error)
	CreateDefinition(ctx context.Context, def Definition, actor string, now time.Time) (StoredDefinition, error)
	UpdateDraft(ctx context.Context, id string, def Definition, expectedVersion int, actor string, now time.Time) (StoredDefinition, error)
	PublishDefinition(ctx context.Context, id string, expectedVersion int, actor string, now time.Time) (StoredDefinition, DefinitionVersion, error)
	SetEnabled(ctx context.Context, id string, enabled bool, actor string, now time.Time) (StoredDefinition, error)
	ListVersions(ctx context.Context, id string, limit int) ([]DefinitionVersion, error)
	RestoreVersion(ctx context.Context, id string, version int, actor string, now time.Time) (StoredDefinition, error)
	DeleteDefinition(ctx context.Context, id string) error
}
