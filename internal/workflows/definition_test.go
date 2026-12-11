package workflows_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/workflows"
)

func TestLoadDirAndValidation(t *testing.T) {
	// Missing directory is valid (opt-in workflows).
	defs, err := workflows.LoadDir(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(defs) != 0 {
		t.Fatalf("missing dir got defs=%v err=%v", defs, err)
	}

	dir := t.TempDir()
	validYAML := `id: welcome_member
name: Welcome Member
trigger:
  event: member.registered
steps:
  - id: send_welcome
    action: mail.send
    to: "{{ event.email }}"
    subject: "Welcome!"
    text: "Hello {{ event.email }}"
    retry:
      max_attempts: 3
      backoff: 10s
  - id: wait_a_bit
    action: delay
    duration: 24h
  - id: notify_crm
    action: http.post
    url: "https://crm.example.com/hooks/member"
    body:
      email: "{{ event.email }}"
`
	if err := os.WriteFile(filepath.Join(dir, "welcome.yaml"), []byte(validYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	defs, err = workflows.LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	if len(defs) != 1 || defs[0].ID != "welcome_member" || !defs[0].IsEnabled() {
		t.Fatalf("unexpected defs: %+v", defs)
	}

	invalidCases := map[string]workflows.Definition{
		"bad id": {
			ID: "Bad-ID", Trigger: workflows.Trigger{Manual: true},
			Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "1m"}},
		},
		"no trigger": {
			ID:    "no_trig",
			Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "1m"}},
		},
		"unknown event": {
			ID: "bad_evt", Trigger: workflows.Trigger{Event: "nope.happened"},
			Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "1m"}},
		},
		"bad cron": {
			ID: "bad_cron", Trigger: workflows.Trigger{Cron: "not-a-cron"},
			Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "1m"}},
		},
		"dup step": {
			ID: "dup_step", Trigger: workflows.Trigger{Manual: true},
			Steps: []workflows.Step{
				{ID: "s1", Action: "delay", Duration: "1m"},
				{ID: "s1", Action: "delay", Duration: "2m"},
			},
		},
		"unknown action": {
			ID: "bad_act", Trigger: workflows.Trigger{Manual: true},
			Steps: []workflows.Step{{ID: "s1", Action: "eval.js"}},
		},
		"bad delay": {
			ID: "bad_delay", Trigger: workflows.Trigger{Manual: true},
			Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "-5s"}},
		},
	}
	for name, def := range invalidCases {
		t.Run(name, func(t *testing.T) {
			if err := def.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

func TestTemplateRenderAndHTTPActionSSRF(t *testing.T) {
	vars := map[string]any{
		"event": map[string]any{"email": "ada@example.com"},
		"steps": map[string]any{
			"step1": map[string]any{"id": "rec_99"},
		},
	}
	got := workflows.RenderString("hi {{ event.email }} id={{ steps.step1.id }} missing={{ event.nope }}", vars)
	if got != "hi ada@example.com id=rec_99 missing=" {
		t.Fatalf("RenderString = %q", got)
	}
	renderedMap := workflows.RenderMap(map[string]any{
		"email": "{{ event.email }}",
		"nested": map[string]any{
			"ref": "{{ steps.step1.id }}",
		},
		"items": []any{"{{ event.email }}", 42},
	}, vars)
	if renderedMap["email"] != "ada@example.com" || renderedMap["nested"].(map[string]any)["ref"] != "rec_99" {
		t.Fatalf("RenderMap = %+v", renderedMap)
	}

	exec := workflows.ActionExecutor{}
	// SSRF protection blocks localhost and private/metadata IPs by default.
	for _, target := range []string{
		"http://127.0.0.1:8080/hook",
		"http://localhost:9000/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/internal",
	} {
		if _, _, err := exec.Execute(context.Background(), workflows.Step{
			ID: "s1", Action: "http.post", URL: target,
		}, vars); err == nil {
			t.Fatalf("expected SSRF error for %s", target)
		}
	}

	// Explicitly opted-in internal sidecar works and returns status+body.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") != "ada@example.com" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	out, _, err := exec.Execute(context.Background(), workflows.Step{
		ID:            "s2",
		Action:        "http.post",
		URL:           srv.URL,
		AllowInternal: true,
		Headers:       map[string]string{"X-Test": "{{ event.email }}"},
		Body:          map[string]any{"email": "{{ event.email }}"},
	}, vars)
	if err != nil {
		t.Fatalf("http.post failed: %v", err)
	}
	if out["status"] != http.StatusOK || !strings.Contains(out["body"].(string), `"ok":true`) {
		t.Fatalf("unexpected http output: %+v", out)
	}
}
