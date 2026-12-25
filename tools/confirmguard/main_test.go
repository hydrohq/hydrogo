package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanConfirmGuard(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("ok_action.svelte", `<script>
import { confirmAction } from '$lib/confirm';
async function remove() {
  if (!(await confirmAction({ title: 'Delete?' }))) return;
  await api.delete('/api/v1/admin/items/1');
}
</script>`)

	write("ok_dialog.svelte", `<script>
import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
async function revoke() {
  await api.post('/api/v1/admin/account/devices/revoke-all', {});
}
</script>
<ConfirmDialog open={false} title="Revoke" onconfirm={revoke} oncancel={() => {}} />`)

	write("ok_allow.svelte", `<script>
async function remove() {
  await api.delete('/api/v1/admin/temp/1'); // confirmguard:allow temporary draft
}
</script>`)

	write("bad_delete.svelte", `<script>
async function remove() {
  await api.delete('/api/v1/admin/items/1');
}
</script>`)

	write("bad_revoke.svelte", `<script>
async function revoke() {
  await api.post('/api/v1/admin/account/devices/revoke-all', {});
}
</script>`)

	problems, err := scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 2 {
		t.Fatalf("expected 2 problems, got %d: %v", len(problems), problems)
	}
	joined := strings.Join(problems, "\n")
	if !strings.Contains(joined, "bad_delete.svelte:3") || !strings.Contains(joined, "bad_revoke.svelte:3") {
		t.Fatalf("unexpected problems: %s", joined)
	}
}
