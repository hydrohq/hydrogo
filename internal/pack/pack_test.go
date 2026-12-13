package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func seedTestPack(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "content-types"), 0o750); err != nil {
		t.Fatal(err)
	}
	manifest := "id: notes-starter\nname: Notes Starter\nversion: 0.1.0\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestFileName), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	notesYAML := "id: notes\nlabel: Notes\ntitle_field: title\nfields:\n  - {id: title, label: Title, kind: text, required: true}\n"
	if err := os.WriteFile(filepath.Join(dir, "content-types", "notes.yaml"), []byte(notesYAML), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestValidateAndApplyDryRunConflictForce(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	seedTestPack(t, src)

	manifest, files, err := ValidateDir(src)
	if err != nil {
		t.Fatalf("validate pack: %v", err)
	}
	if manifest.ID != "notes-starter" || len(files) != 1 || files[0] != "content-types/notes.yaml" {
		t.Fatalf("unexpected manifest/files: %+v %v", manifest, files)
	}

	// Dry run leaves target untouched.
	rep, err := Apply(src, dst, ApplyOptions{DryRun: true})
	if err != nil || !rep.DryRun || len(rep.Applied) != 1 {
		t.Fatalf("dry-run apply: rep=%+v err=%v", rep, err)
	}
	if _, statErr := os.Stat(filepath.Join(dst, "content-types", "notes.yaml")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("dry-run should not write target files")
	}

	// Real apply writes file.
	if _, err := Apply(src, dst, ApplyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// Second apply without --force refuses with ConflictError.
	_, err = Apply(src, dst, ApplyOptions{})
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("expected ConflictError, got %v", err)
	}

	// With --force succeeds.
	if _, err := Apply(src, dst, ApplyOptions{Force: true}); err != nil {
		t.Fatalf("force apply: %v", err)
	}
}

func TestValidateRejectsInvalidContentTypesAndSymlinks(t *testing.T) {
	bad := t.TempDir()
	seedTestPack(t, bad)
	if err := os.WriteFile(filepath.Join(bad, "content-types", "notes.yaml"), []byte("id: NOT_VALID!\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateDir(bad); err == nil {
		t.Fatal("expected invalid content-types yaml to fail validation")
	}

	symDir := t.TempDir()
	seedTestPack(t, symDir)
	if err := os.Symlink("/etc/passwd", filepath.Join(symDir, "content-types", "link.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateDir(symDir); err == nil {
		t.Fatal("expected symlink inside pack to be rejected")
	}
}

func TestFetchRemoteTarballAndNormalizeTopDir(t *testing.T) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	files := map[string]string{
		"starter-v1/hydro-pack.yaml":         "id: remote-notes\nname: Remote Notes\nversion: 1.0.0\n",
		"starter-v1/content-types/note.yaml": "id: note\nlabel: Note\nfields:\n  - {id: title, label: Title, kind: text}\n",
	}
	for name, body := range files {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gw.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	dest := t.TempDir()
	if err := FetchRemote(context.Background(), srv.URL+"/pack.tar.gz", dest); err != nil {
		t.Fatalf("FetchRemote: %v", err)
	}
	manifest, gotFiles, err := ValidateDir(dest)
	if err != nil {
		t.Fatalf("ValidateDir remote: %v", err)
	}
	if manifest.ID != "remote-notes" || len(gotFiles) != 1 {
		t.Fatalf("unexpected remote pack: %+v %v", manifest, gotFiles)
	}
}
