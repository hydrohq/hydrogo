package service

import (
	"context"
	"errors"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/modules/pages"
)

type extendedRepo struct {
	countingPublicRepository
}

func (r *extendedRepo) ListRelatedPublished(_ context.Context, _ database.Executor, _, _ string, _ int) ([]pages.Page, error) {
	return []pages.Page{{ID: "rel-1"}}, nil
}

func (r *extendedRepo) GetRevisionSlug(_ context.Context, _ database.Executor, _ string, _ int) (string, string, error) {
	return "en", "published-slug", nil
}

func TestPagesServiceRelatedAndPublishedSlugMax(t *testing.T) {
	ctx := context.Background()
	var empty ContentService
	if _, err := empty.Related(ctx, nil, pages.Page{ID: "p1", Locale: "en"}, 3); !errors.Is(err, ErrDependencyRequired) {
		t.Fatalf("expected ErrDependencyRequired, got %v", err)
	}
	if _, _, err := empty.PublishedSlug(ctx, nil, "p1"); !errors.Is(err, ErrDependencyRequired) {
		t.Fatalf("expected ErrDependencyRequired on PublishedSlug, got %v", err)
	}

	plain := ContentService{Pages: &countingPublicRepository{page: pages.Page{ID: "p1", Locale: "en"}}}
	if _, err := plain.Related(ctx, nil, pages.Page{ID: "p1", Locale: "en"}, 0); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("expected ErrInvalidPage for limit=0, got %v", err)
	}
	if _, err := plain.Related(ctx, nil, pages.Page{ID: "p1", Locale: "en"}, 3); !errors.Is(err, ErrDependencyRequired) {
		t.Fatalf("expected ErrDependencyRequired for plain repo, got %v", err)
	}

	rev := 2
	ext := &extendedRepo{countingPublicRepository{page: pages.Page{ID: "p1", Locale: "en", PublishedRevision: &rev}}}
	svc := ContentService{Pages: ext}
	rel, err := svc.Related(ctx, nil, pages.Page{ID: "p1", Locale: "en"}, 2)
	if err != nil || len(rel) != 1 || rel[0].ID != "rel-1" {
		t.Fatalf("Related = %+v err=%v", rel, err)
	}
	// Stub GetContent returns PublishedRevision == nil -> empty slug without error.
	if loc, slug, err := svc.PublishedSlug(ctx, nil, "p1"); err != nil || loc != "" || slug != "" {
		t.Fatalf("PublishedSlug nil rev = %q %q %v", loc, slug, err)
	}
}
