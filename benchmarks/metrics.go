package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Percentiles holds latency summary statistics in nanoseconds/durations.
type Percentiles struct {
	P50 time.Duration
	P95 time.Duration
	P99 time.Duration
}

// CalcPercentiles computes p50, p95, and p99 from a slice of durations.
// It sorts a copy of the input slice so callers retain their original order.
func CalcPercentiles(latencies []time.Duration) Percentiles {
	if len(latencies) == 0 {
		return Percentiles{}
	}
	sorted := make([]time.Duration, len(latencies))
	copy(sorted, latencies)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	return Percentiles{
		P50: percentileAt(sorted, 50),
		P95: percentileAt(sorted, 95),
		P99: percentileAt(sorted, 99),
	}
}

func percentileAt(sorted []time.Duration, pct int) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	idx := (n * pct) / 100
	if idx >= n {
		idx = n - 1
	}
	if idx < 0 {
		idx = 0
	}
	return sorted[idx]
}

// DurationMillis converts a time.Duration to milliseconds with microsecond precision.
func DurationMillis(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// BytesToMiB converts bytes to mebibytes.
func BytesToMiB(b int64) float64 {
	return float64(b) / (1024.0 * 1024.0)
}

// KiBToMiB converts kibibytes to mebibytes.
func KiBToMiB(kib int64) float64 {
	return float64(kib) / 1024.0
}

// ReadProcessRSS returns the resident set size (RSS) of pid in KiB. It reads
// /proc/<pid>/status on Linux and never starts a subprocess; on other
// platforms, or when /proc is unavailable, it returns an error.
func ReadProcessRSS(pid int) (int64, error) {
	if pid <= 0 {
		return 0, fmt.Errorf("invalid pid: %d", pid)
	}
	if runtime.GOOS != "linux" {
		return 0, fmt.Errorf("process RSS is only readable from /proc on linux")
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, fmt.Errorf("read /proc/%d/status: %w", pid, err)
	}
	rss, err := ParseProcStatusRSS(string(data))
	if err != nil {
		return 0, fmt.Errorf("read /proc/%d/status: %w", pid, err)
	}
	return rss, nil
}

// ParseProcStatusRSS extracts VmRSS in KiB from the contents of /proc/<pid>/status.
func ParseProcStatusRSS(content string) (int64, error) {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "VmRSS:"))
		if len(fields) == 0 {
			return 0, fmt.Errorf("malformed VmRSS line: %q", line)
		}
		val, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse VmRSS %q: %w", fields[0], err)
		}
		return val, nil
	}
	return 0, fmt.Errorf("VmRSS not found in proc status")
}
