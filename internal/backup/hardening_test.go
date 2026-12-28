package backup

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestPostgresAdminDSN(t *testing.T) {
	got, err := postgresAdminDSN("postgres://hydro:secret@127.0.0.1:5432/hydro_prod?sslmode=disable")
	if err != nil {
		t.Fatalf("postgresAdminDSN: %v", err)
	}
	want := "postgres://hydro:secret@127.0.0.1:5432/postgres?sslmode=disable"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := postgresAdminDSN("postgres://127.0.0.1:5432/hydro_prod"); err == nil {
		t.Fatal("expected error for DSN missing user")
	}
	if _, err := postgresAdminDSN("://bad"); err == nil {
		t.Fatal("expected error for malformed DSN")
	}
}

func TestMySQLFlavorAndTLSArgs(t *testing.T) {
	if err := mysqlFlavorProblem("mysqldump from 11.4.2-MariaDB", "8.0.39"); !errors.Is(err, ErrMySQLClientMismatch) {
		t.Fatalf("expected ErrMySQLClientMismatch, got %v", err)
	}
	if err := mysqlFlavorProblem("mysqldump from 11.4.2-MariaDB", "11.4.2-MariaDB"); err != nil {
		t.Fatalf("matching mariadb should pass: %v", err)
	}
	if err := mysqlFlavorProblem("mysqldump Ver 8.0.39", "8.0.39"); err != nil {
		t.Fatalf("matching mysql should pass: %v", err)
	}

	dir := t.TempDir()
	var fakeMySQL, fakeMaria string
	if runtime.GOOS == "windows" {
		fakeMySQL = filepath.Join(dir, "fake-mysql.bat")
		fakeMaria = filepath.Join(dir, "fake-maria.bat")
		if err := os.WriteFile(fakeMySQL, []byte("@echo mysqldump  Ver 8.0.39\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fakeMaria, []byte("@echo mysqldump from 11.4.2-MariaDB\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		fakeMySQL = filepath.Join(dir, "fake-mysql.sh")
		fakeMaria = filepath.Join(dir, "fake-maria.sh")
		if err := os.WriteFile(fakeMySQL, []byte("#!/bin/sh\necho 'mysqldump  Ver 8.0.39'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fakeMaria, []byte("#!/bin/sh\necho 'mysqldump from 11.4.2-MariaDB'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	cases := []struct {
		name string
		bin  string
		cfg  *mysql.Config
		want []string
	}{
		{"mysql disabled", fakeMySQL, &mysql.Config{TLSConfig: "false"}, []string{"--ssl-mode=DISABLED"}},
		{"mysql required", fakeMySQL, &mysql.Config{TLSConfig: "true"}, []string{"--ssl-mode=REQUIRED"}},
		{"mysql preferred", fakeMySQL, &mysql.Config{TLSConfig: "preferred"}, []string{"--ssl-mode=PREFERRED"}},
		{"maria skip ssl", fakeMaria, &mysql.Config{TLSConfig: ""}, []string{"--skip-ssl"}},
		{"maria ssl", fakeMaria, &mysql.Config{TLSConfig: "true"}, []string{"--ssl"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mysqlTLSArgs(ctx, tc.bin, tc.cfg)
			if err != nil {
				t.Fatalf("mysqlTLSArgs: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	if _, err := mysqlTLSArgs(ctx, fakeMySQL, &mysql.Config{TLS: &tls.Config{MinVersion: tls.VersionTLS12}}); err == nil {
		t.Fatal("expected error for custom TLS config")
	}
	if _, err := mysqlTLSArgs(ctx, fakeMySQL, &mysql.Config{TLSConfig: "custom-name"}); err == nil {
		t.Fatal("expected error for unsupported TLSConfig value")
	}
	if err := checkMySQLClientFlavor(ctx, fakeMySQL, &mysql.Config{}); err != nil {
		t.Fatalf("mysql client flavor check failed: %v", err)
	}
}

func TestRollbackActivation(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active")
	rollback := filepath.Join(dir, "rollback")
	if err := os.MkdirAll(active, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(active, "bad.txt"), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rollback, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rollback, "good.txt"), []byte("good"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rollbackActivation(active, rollback, true); err != nil {
		t.Fatalf("rollbackActivation: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(active, "good.txt"))
	if err != nil || string(data) != "good" {
		t.Fatalf("expected restored good.txt, got %q err=%v", data, err)
	}

	if err := rollbackActivation(active, rollback, false); err != nil {
		t.Fatalf("rollbackActivation without prior active: %v", err)
	}
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatalf("expected active dir removed, got err=%v", err)
	}
}

func TestS3DispatcherValidationAndLocalMock(t *testing.T) {
	if _, err := NewS3Dispatcher(S3Config{}); err == nil {
		t.Fatal("expected error for empty S3Config")
	}
	if _, err := NewS3Dispatcher(S3Config{
		Endpoint: "ftp://bad.example.test", Bucket: "b", AccessKey: "k", SecretKey: "s",
	}); err == nil {
		t.Fatal("expected error for invalid S3 endpoint scheme")
	}

	now := time.Now().UTC().Truncate(time.Second)
	oldTime := now.Add(-10 * 24 * time.Hour).Format(time.RFC3339)
	newTime := now.Add(-1 * time.Hour).Format(time.RFC3339)

	deleted := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("list-type") == "2" {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>backups</Name>
  <Prefix>hydro/</Prefix>
  <KeyCount>3</KeyCount>
  <IsTruncated>false</IsTruncated>
  <Contents>
    <Key>hydro/old.tar.gz</Key>
    <LastModified>` + oldTime + `</LastModified>
    <ETag>"1"</ETag>
    <Size>123</Size>
  </Contents>
  <Contents>
    <Key>hydro/new.tar.gz</Key>
    <LastModified>` + newTime + `</LastModified>
    <ETag>"2"</ETag>
    <Size>456</Size>
  </Contents>
  <Contents>
    <Key>hydro/ignore.txt</Key>
    <LastModified>` + oldTime + `</LastModified>
    <ETag>"3"</ETag>
    <Size>10</Size>
  </Contents>
</ListBucketResult>`))
				return
			}
			if _, ok := r.URL.Query()["location"]; ok {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">us-east-1</LocationConstraint>`))
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			deleted++
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPost:
			if _, ok := r.URL.Query()["uploads"]; ok {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><InitiateMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Bucket>backups</Bucket><Key>hydro/snap.tar.gz</Key><UploadId>up-1</UploadId></InitiateMultipartUploadResult>`))
				return
			}
			if r.URL.Query().Get("uploadId") != "" {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><CompleteMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Bucket>backups</Bucket><Key>hydro/snap.tar.gz</Key><ETag>"done-1"</ETag></CompleteMultipartUploadResult>`))
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodPut:
			w.Header().Set("ETag", `"put-ok"`)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	d, err := NewS3Dispatcher(S3Config{
		Endpoint:       server.URL,
		Bucket:         "backups",
		Region:         "us-east-1",
		AccessKey:      "test-key",
		SecretKey:      "test-secret",
		Prefix:         "/hydro/",
		ForcePathStyle: true,
	})
	if err != nil {
		t.Fatalf("NewS3Dispatcher: %v", err)
	}

	ctx := context.Background()
	// Nil dispatcher guards
	var nilDisp *S3Dispatcher
	if err := nilDisp.UploadSnapshot(ctx, t.TempDir(), "a.tar.gz"); err == nil {
		t.Fatal("expected error on nil dispatcher upload")
	}
	if _, err := nilDisp.Prune(ctx, 24*time.Hour, now); err == nil {
		t.Fatal("expected error on nil dispatcher prune")
	}
	if _, err := nilDisp.ListRecent(ctx, 5); err == nil {
		t.Fatal("expected error on nil dispatcher list")
	}

	// Bad object name / retention / limit guards
	if err := d.UploadSnapshot(ctx, t.TempDir(), "../evil.tar.gz"); err == nil {
		t.Fatal("expected error for path traversal object name")
	}
	if err := d.UploadSnapshot(ctx, t.TempDir(), "evil.zip"); err == nil {
		t.Fatal("expected error for non-tar.gz object name")
	}
	if _, err := d.Prune(ctx, time.Hour, now); err == nil {
		t.Fatal("expected error for retention < 24h")
	}
	if _, err := d.ListRecent(ctx, 0); err == nil {
		t.Fatal("expected error for limit 0")
	}

	// ListRecent returns newest-first and ignores non-tar.gz
	recent, err := d.ListRecent(ctx, 10)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if len(recent) != 2 || recent[0].Name != "new.tar.gz" || recent[1].Name != "old.tar.gz" {
		t.Fatalf("unexpected ListRecent: %+v", recent)
	}

	// Prune deletes only old .tar.gz
	removed, err := d.Prune(ctx, 7*24*time.Hour, now)
	if err != nil || removed != 1 || deleted != 1 {
		t.Fatalf("Prune removed=%d deleted=%d err=%v", removed, deleted, err)
	}

	// UploadSnapshot streams archive to mock S3
	snapDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(snapDir, "data.txt"), []byte("snapshot-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.UploadSnapshot(ctx, snapDir, "snap.tar.gz"); err != nil {
		t.Fatalf("UploadSnapshot: %v", err)
	}

	// RunDaily exits immediately on canceled context or invalid hour
	RunDaily(ctx, 25, func(context.Context) error { return nil }, nil)
	RunDaily(ctx, 3, nil, nil)
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	done := make(chan struct{})
	go func() {
		RunDaily(cancelCtx, 3, func(context.Context) error { return nil }, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunDaily did not exit after context cancellation")
	}
	_ = strings.TrimSpace
}
