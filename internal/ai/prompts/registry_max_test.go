package prompts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMustLoadRenderAndOverrideFormats(t *testing.T) {
	if _, err := Load("   "); err != ErrNotFound {
		t.Fatalf("blank id err = %v, want ErrNotFound", err)
	}
	if _, err := Load("nonexistent-prompt-xyz"); err != ErrNotFound {
		t.Fatalf("missing id err = %v, want ErrNotFound", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected MustLoad panic for missing prompt")
		}
	}()
	_ = MustLoad("nonexistent-prompt-xyz")
}

func TestOverrideDirJSONKVAndTraversalRejection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HYDRO_PROMPTS_DIR", dir)

	// JSON header prompt
	jsonPrompt := `{"id":"custom_json","version":"2.0.0","description":"JSON desc"}` + "\nHello {{name}} and {role}"
	if err := os.WriteFile(filepath.Join(dir, "custom_json.prompt"), []byte(jsonPrompt), 0o600); err != nil {
		t.Fatal(err)
	}
	// KV header prompt with unknown header line and separator
	kvPrompt := "ID: custom_kv\nVERSION: 3.1.0\nDESCRIPTION: KV desc\nEXTRA: ignored\n---\nLine for {user}"
	if err := os.WriteFile(filepath.Join(dir, "custom_kv.prompt"), []byte(kvPrompt), 0o600); err != nil {
		t.Fatal(err)
	}
	// Plain body without header
	if err := os.WriteFile(filepath.Join(dir, "plain_body"), []byte("Plain greeting {who}"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Subdirectory must be ignored by List()
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}

	p := MustLoad("custom_json")
	if p.Version != "2.0.0" || p.Description != "JSON desc" || p.Hash == "" {
		t.Fatalf("unexpected json prompt: %+v", p)
	}
	rendered, _, err := Render("custom_json", map[string]string{"name": "Ada", "role": "admin"})
	if err != nil || rendered != "Hello Ada and admin" {
		t.Fatalf("Render = %q err=%v", rendered, err)
	}
	if got := MustRender("custom_kv", map[string]string{"user": "Lin"}); got != "Line for Lin" {
		t.Fatalf("MustRender = %q", got)
	}
	if got := MustRender("plain_body", map[string]string{"who": "team"}); got != "Plain greeting team" {
		t.Fatalf("plain plain_body render = %q", got)
	}
	// Traversal attempt must be rejected by loadFromDir.
	if _, err := loadFromDir(dir, "../custom_json"); err != ErrNotFound {
		t.Fatalf("traversal loadFromDir err = %v, want ErrNotFound", err)
	}

	list, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	ids := map[string]bool{}
	for _, item := range list {
		ids[item.ID] = true
	}
	for _, want := range []string{"custom_json", "custom_kv", "plain_body"} {
		if !ids[want] {
			t.Fatalf("List missing override prompt %q", want)
		}
	}
}
