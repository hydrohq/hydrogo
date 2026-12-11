package hydrogo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/cron"
)

// CronJob describes a recurring scheduled task registered on an App.
type CronJob struct {
	Name string
	Spec string
	Run  func(context.Context, *Runtime) error
}

// Cron registers a named five-field cron job ("minute hour day month weekday",
// evaluated in UTC). Multi-instance deployments coordinate execution through
// HydroGo's durable job lease store so each minute fires at most once.
func (a *App) Cron(name, spec string, fn func(context.Context, *Runtime) error) error {
	if a == nil {
		return errors.New("app is required")
	}
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" || fn == nil {
		return errors.New("cron name and function are required")
	}
	trimmedSpec := strings.TrimSpace(spec)
	if _, err := cron.Parse(trimmedSpec); err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", trimmedSpec, err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cronNames == nil {
		a.cronNames = make(map[string]struct{})
	}
	if _, exists := a.cronNames[trimmedName]; exists {
		return fmt.Errorf("duplicate cron job %q", trimmedName)
	}
	a.cronNames[trimmedName] = struct{}{}
	a.crons = append(a.crons, CronJob{Name: trimmedName, Spec: trimmedSpec, Run: fn})
	return nil
}

// CronJobs returns a snapshot copy of registered cron jobs.
func (a *App) CronJobs() []CronJob {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]CronJob(nil), a.crons...)
}
