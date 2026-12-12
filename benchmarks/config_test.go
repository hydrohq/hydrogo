package main

import (
	"strings"
	"testing"
	"time"
)

func validConfig() BackendConfig {
	return BackendConfig{
		Dialect:          "sqlite",
		Duration:         3 * time.Second,
		ReadConcurrency:  25,
		WriteConcurrency: 25,
		SeedCount:        200,
	}
}

func TestValidateBackendConfigAcceptsDefaults(t *testing.T) {
	if err := ValidateBackendConfig(validConfig()); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
}

func TestValidateBackendConfigRejectsNonPositiveFlags(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*BackendConfig)
		want   string
	}{
		{"zero duration", func(c *BackendConfig) { c.Duration = 0 }, "duration"},
		{"negative duration", func(c *BackendConfig) { c.Duration = -time.Second }, "duration"},
		{"zero read concurrency", func(c *BackendConfig) { c.ReadConcurrency = 0 }, "read-concurrency"},
		{"negative read concurrency", func(c *BackendConfig) { c.ReadConcurrency = -5 }, "read-concurrency"},
		{"zero write concurrency", func(c *BackendConfig) { c.WriteConcurrency = 0 }, "write-concurrency"},
		{"negative write concurrency", func(c *BackendConfig) { c.WriteConcurrency = -1 }, "write-concurrency"},
		{"zero seed", func(c *BackendConfig) { c.SeedCount = 0 }, "seed"},
		{"negative seed", func(c *BackendConfig) { c.SeedCount = -1 }, "seed"},
		{"missing dialect", func(c *BackendConfig) { c.Dialect = "" }, "dialect"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			tc.mutate(&cfg)
			err := ValidateBackendConfig(cfg)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error to mention %q, got %v", tc.want, err)
			}
		})
	}
}

func TestRunBackendBenchmarkRejectsInvalidConfigBeforeRunning(t *testing.T) {
	cfg := validConfig()
	cfg.Duration = 0
	if _, err := RunBackendBenchmark("/nonexistent/hydro", cfg); err == nil {
		t.Fatal("expected invalid config to fail before starting the server")
	}
}
