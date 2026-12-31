package main

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/internal/ops"
	"github.com/hydrohq/hydrogo/internal/storage"
)

const (
	defaultAlarmWatchInterval   = 5 * time.Minute
	defaultError5xxSpikePercent = 0.05
)

func (a *serveApp) evaluateOperationalAlarms(ctx context.Context, readinessFailed bool) []ops.Alarm {
	snap := ops.Snapshot{
		Now:                    time.Now().UTC(),
		ReadinessFailed:        readinessFailed,
		Error5xxRatioThreshold: defaultError5xxSpikePercent,
	}
	if a.cfg.Media.MinFreeBytes > 0 && strings.TrimSpace(a.cfg.Media.Dir) != "" {
		if freeBytes, err := storage.AvailableBytes(a.cfg.Media.Dir); err == nil {
			snap.DiskFreeBytes = freeBytes
			snap.DiskMinBytes = uint64(a.cfg.Media.MinFreeBytes)
		}
	}
	if a.db != nil {
		deadLetteredLiteral := "1"
		if a.cfg.Database.Dialect == database.Postgres {
			deadLetteredLiteral = "TRUE"
		}
		var count int64
		if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE dead_lettered = "+deadLetteredLiteral+" AND type <> 'ext_cron'").Scan(&count); err == nil {
			snap.DeadLettered = count
		}
	}
	if a.metrics != nil {
		ms := a.metrics.Snapshot()
		snap.Requests = ms.Requests
		snap.Errors5xx = ms.Errors5xx
	}
	return ops.Evaluate(snap)
}

// runOperationalAlarmWatcher periodically evaluates critical operational alarms
// and sends one notification when new critical codes appear plus one recovery
// notification once all active critical alarms clear.
func (a *serveApp) runOperationalAlarmWatcher(ctx context.Context, notifier notify.Sender, interval time.Duration, ready func(context.Context) error) {
	if notifier == nil || interval <= 0 {
		return
	}
	logger := a.logger
	if logger == nil {
		logger = slog.Default()
	}
	active := make(map[string]ops.Alarm)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	evaluateOnce := func() {
		readinessFailed := false
		if ready != nil {
			checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if err := ready(checkCtx); err != nil {
				readinessFailed = true
			}
			cancel()
		}
		alarms := a.evaluateOperationalAlarms(ctx, readinessFailed)
		current := make(map[string]ops.Alarm)
		var added []ops.Alarm
		for _, alarm := range alarms {
			if alarm.Severity != "critical" {
				continue
			}
			current[alarm.Code] = alarm
			if _, seen := active[alarm.Code]; !seen {
				added = append(added, alarm)
			}
		}
		if len(added) > 0 {
			sort.Slice(added, func(i, j int) bool { return added[i].Code < added[j].Code })
			lines := make([]string, 0, len(added))
			for _, al := range added {
				lines = append(lines, fmt.Sprintf("- [%s] %s", al.Code, al.Message))
			}
			msg := notify.Message{
				Title: fmt.Sprintf("HydroGo critical alarm (%d)", len(added)),
				Body:  strings.Join(lines, "\n"),
			}
			if err := notifier.Send(ctx, msg); err != nil {
				logger.Warn("operational alarm notification failed", "error", err)
			}
		} else if len(active) > 0 && len(current) == 0 {
			msg := notify.Message{
				Title: "HydroGo alarms recovered",
				Body:  "All previously active critical operational alarms have cleared.",
			}
			if err := notifier.Send(ctx, msg); err != nil {
				logger.Warn("operational alarm recovery notification failed", "error", err)
			}
		}
		active = current
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			evaluateOnce()
		}
	}
}
