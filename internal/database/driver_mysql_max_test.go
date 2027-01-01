//go:build !hydro_compact

package database

import (
	"strings"
	"testing"
)

func TestPrepareMySQLDSNMaxCoverage(t *testing.T) {
	dsn, err := prepareMySQLDSN("user:pass@tcp(127.0.0.1:3306)/app")
	if err != nil || !strings.Contains(dsn, "parseTime=true") || !strings.Contains(dsn, "multiStatements=true") {
		t.Fatalf("prepareMySQLDSN = (%q, %v)", dsn, err)
	}
	if _, err := prepareMySQLDSN("://not-a-dsn"); err == nil {
		t.Fatal("expected invalid MySQL DSN error")
	}
}
