package main

import (
	"errors"
	"strings"
	"testing"
)

func TestSeedSchemaHint(t *testing.T) {
	if err := seedSchemaHint(nil); err != nil {
		t.Fatalf("nil error changed: %v", err)
	}
	for _, msg := range []string{"no such table: pages", "Error 1146: Table 'hydro.pages' doesn't exist"} {
		err := seedSchemaHint(errors.New(msg))
		if err == nil || !strings.Contains(err.Error(), `run "hydro migrate" first`) || !strings.Contains(err.Error(), msg) {
			t.Fatalf("hint for %q = %v", msg, err)
		}
	}
	plain := errors.New("connection refused")
	if got := seedSchemaHint(plain); got != plain {
		t.Fatalf("unrelated error changed: %v", got)
	}
}
