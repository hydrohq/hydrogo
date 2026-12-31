// Package ops contains deterministic operational alarm evaluation.
package ops

import "time"

// Snapshot holds the bounded operational inputs inspected by Evaluate.
type Snapshot struct {
	Now                    time.Time
	LastBackup             time.Time
	BackupMaxAge           time.Duration
	DiskFreeBytes          uint64
	DiskMinBytes           uint64
	MigrationFailed        bool
	ReadinessFailed        bool
	SMTPFailures           int
	DeadLettered           int64
	Requests               uint64
	Errors5xx              uint64
	Error5xxRatioThreshold float64
	PostgresBypassRLS      bool
}

// Alarm represents one deterministic operational condition requiring attention.
type Alarm struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

const minRequestsFor5xxRatio = 20

// Evaluate inspects s and returns active operational alarms in a stable order.
func Evaluate(s Snapshot) []Alarm {
	alarms := make([]Alarm, 0, 8)
	if s.BackupMaxAge > 0 && (s.LastBackup.IsZero() || s.Now.Sub(s.LastBackup) > s.BackupMaxAge) {
		alarms = append(alarms, Alarm{Code: "backup_stale", Severity: "critical", Message: "last successful backup is outside the allowed age"})
	}
	if s.DiskMinBytes > 0 && s.DiskFreeBytes < s.DiskMinBytes {
		alarms = append(alarms, Alarm{Code: "disk_low", Severity: "critical", Message: "free disk space is below the activation threshold"})
	}
	if s.MigrationFailed {
		alarms = append(alarms, Alarm{Code: "migration_failed", Severity: "critical", Message: "last migration did not complete successfully"})
	}
	if s.ReadinessFailed {
		alarms = append(alarms, Alarm{Code: "readiness_failed", Severity: "critical", Message: "readiness checks are failing and the instance is not safe to receive traffic"})
	}
	if s.PostgresBypassRLS {
		alarms = append(alarms, Alarm{Code: "postgres_bypass_rls", Severity: "critical", Message: "PostgreSQL role has SUPERUSER or BYPASSRLS; tenant row-level security is bypassed"})
	}
	if s.Error5xxRatioThreshold > 0 && s.Requests >= minRequestsFor5xxRatio && s.Errors5xx > 0 {
		if float64(s.Errors5xx)/float64(s.Requests) >= s.Error5xxRatioThreshold {
			alarms = append(alarms, Alarm{Code: "errors_5xx_spike", Severity: "critical", Message: "HTTP 5xx error ratio exceeded the configured threshold"})
		}
	}
	if s.SMTPFailures > 0 {
		alarms = append(alarms, Alarm{Code: "smtp_delivery", Severity: "warning", Message: "notification delivery failures require provider review"})
	}
	if s.DeadLettered > 0 {
		alarms = append(alarms, Alarm{Code: "jobs_dead_lettered", Severity: "warning", Message: "dead-lettered jobs require operator review or replay"})
	}
	return alarms
}
