package tenant

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func buildTestSnapshot(t *testing.T, table TableExport) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	writeFile := func(name string, payload []byte) {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(payload))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	manifest, _ := json.Marshal(SnapshotManifest{
		FormatVersion: 1,
		TenantID:      "alpha",
		ExportedAt:    time.Now().UTC(),
		TableCounts:   map[string]int64{table.Name: int64(len(table.Rows))},
	})
	writeFile("manifest.json", manifest)
	tableBytes, _ := json.Marshal(table)
	writeFile("tables/"+table.Name+".json", tableBytes)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestImportSnapshotRejectsDisallowedTableAndBadColumn(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	badTable := buildTestSnapshot(t, TableExport{
		Name: "tenant_governance",
		Rows: []map[string]any{{"id": "evil", "tenant_id": "evil"}},
	})
	if _, err := ImportSnapshot(context.Background(), db, "sqlite", badTable, "alpha"); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot for disallowed table, got %v", err)
	}

	badCol := buildTestSnapshot(t, TableExport{
		Name: "pages",
		Rows: []map[string]any{{"id; DROP TABLE pages; --": "x"}},
	})
	if _, err := ImportSnapshot(context.Background(), db, "sqlite", badCol, "alpha"); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot for invalid column, got %v", err)
	}
}
