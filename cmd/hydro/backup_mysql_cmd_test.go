package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeFakeMySQLTools(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		// The fake mysqldump/mysql are POSIX shell scripts and cannot be
		// executed by CreateProcess on Windows; the command plumbing itself is
		// covered on every platform by TestBackupMySQLRequiresMySQLDialect.
		t.Skip("fake MySQL tools are POSIX shell scripts; skipped on Windows")
	}
	dir := t.TempDir()
	dump := filepath.Join(dir, "mysqldump")
	dumpScript := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "mysqldump  Ver 8.0.36 for Linux"; exit 0; fi
for a in "$@"; do
  case "$a" in --result-file=*) f="${a#--result-file=}"; printf 'CREATE TABLE pages (id varchar(64));\n' > "$f";; esac
done
exit 0
`
	restore := filepath.Join(dir, "mysql")
	restoreScript := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "mysql  Ver 8.0.36 for Linux"; exit 0; fi
cat >/dev/null
exit 0
`
	if err := os.WriteFile(dump, []byte(dumpScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(restore, []byte(restoreScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return dump, restore
}

func TestBackupAndRestoreMySQLCommands(t *testing.T) {
	dumpTool, restoreTool := writeFakeMySQLTools(t)
	t.Setenv("HYDRO_MYSQLDUMP", dumpTool)
	t.Setenv("HYDRO_MYSQL", restoreTool)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(root, "media")
	if err := os.MkdirAll(media, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(media, "a.txt"), []byte("media"), 0o640); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(root, "snap")
	dsn := "hydro:secret@tcp(127.0.0.1:3306)/hydro"
	var out, errOut bytes.Buffer
	if err := backupCommand([]string{"mysql", "--destination", snapshot, "--media-dir", media, "--database-dialect", "mysql", "--database-dsn", dsn}, &out, &errOut); err != nil {
		t.Fatalf("backup mysql: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "backup-created dialect=mysql") {
		t.Fatalf("unexpected output: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(snapshot, "manifest.json")); err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	restored := filepath.Join(root, "restored")
	out.Reset()
	errOut.Reset()
	if err := restoreCommand([]string{"mysql", "--snapshot", snapshot, "--destination", restored, "--sessions-revoked", "--egress-quarantined", "--old-writes-blocked", "--database-dialect", "mysql", "--database-dsn", dsn}, &out, &errOut); err != nil {
		t.Fatalf("restore mysql: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "restore-staged dialect=mysql") {
		t.Fatalf("unexpected output: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(restored, "RESTORE_QUARANTINED.json")); err != nil {
		t.Fatalf("restore marker missing: %v", err)
	}
}

func TestBackupMySQLRequiresMySQLDialect(t *testing.T) {
	var out, errOut bytes.Buffer
	err := backupCommand([]string{"mysql", "--destination", filepath.Join(t.TempDir(), "snap")}, &out, &errOut)
	if err == nil || strings.Contains(err.Error(), "unknown backup subcommand") {
		t.Fatalf("backup mysql was not recognized: %v", err)
	}
	err = restoreCommand([]string{"mysql", "--snapshot", "x", "--destination", "y"}, &out, &errOut)
	if err == nil || strings.Contains(err.Error(), "unknown restore subcommand") {
		t.Fatalf("restore mysql was not recognized: %v", err)
	}
}
