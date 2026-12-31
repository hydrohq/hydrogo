package media

import (
	"errors"
	"strings"
	"testing"
)

func TestFoldersAndOptimizerConstructorsMax(t *testing.T) {
	f, err := NewFolder("  Hero Images ", "parent-1")
	if err != nil {
		t.Fatalf("NewFolder: %v", err)
	}
	if f.Name != "Hero Images" || f.ParentID != "parent-1" || f.ID == "" {
		t.Fatalf("unexpected folder: %+v", f)
	}
	for _, bad := range []string{"", "   ", "a/b", `a\b`, "a\x00b", strings.Repeat("x", 129)} {
		if _, err := NewFolder(bad, ""); !errors.Is(err, ErrInvalidFolder) {
			t.Fatalf("expected ErrInvalidFolder for %q, got %v", bad, err)
		}
	}

	opt := NewOptimizer(t.TempDir(), 2, nil, nil, "")
	if opt == nil {
		t.Fatal("expected non-nil optimizer")
	}
	opt.SetBlobStore(nil)
}
