package search

import (
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

func TestSearchTextAndFTSHelpersMax(t *testing.T) {
	if got := sqlPlaceholder(database.Postgres, 3); got != "$3" {
		t.Fatalf("pg placeholder = %q", got)
	}
	if got := sqlPlaceholder(database.SQLite, 3); got != "?" {
		t.Fatalf("sqlite placeholder = %q", got)
	}

	long := strings.Repeat("word ", 60)
	sn := snippet(long, nil)
	if !strings.HasSuffix(sn, "…") {
		t.Fatalf("expected truncated snippet ellipsis, got %q", sn)
	}
	if got := snippet("  hello   world ", nil); got != "hello world" {
		t.Fatalf("snippet normalize = %q", got)
	}

	if q := sqliteFTSQuery("!!! ---"); q != "" {
		t.Fatalf("expected empty FTS query for punctuation, got %q", q)
	}
	if q := sqliteFTSQuery("HydroGo CMS!"); q == "" {
		t.Fatal("expected non-empty FTS query")
	}

	t1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	hits := []CollectionHit{
		{RecordID: "b", Score: 1.0, UpdatedAt: t1},
		{RecordID: "a", Score: 1.0, UpdatedAt: t1},
		{RecordID: "c", Score: 1.0, UpdatedAt: t2},
		{RecordID: "top", Score: 2.0, UpdatedAt: t1},
	}
	sortCollectionHits(hits)
	if hits[0].RecordID != "top" || hits[1].RecordID != "c" || hits[2].RecordID != "a" || hits[3].RecordID != "b" {
		t.Fatalf("unexpected hit order: %+v", hits)
	}
}
