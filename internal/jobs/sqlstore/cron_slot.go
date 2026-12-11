package sqlstore

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

const extCronJobType = "ext_cron"

// TryClaimCronSlot atomically claims a once-per-window execution slot for a
// scheduled extension cron job by inserting a leased row keyed by id.
// It returns true only for the caller that won the unique primary key insert.
func (s Store) TryClaimCronSlot(ctx context.Context, db database.Executor, id, payload, owner string, now time.Time, hold time.Duration) (bool, error) {
	if err := database.RequireExecutor(db); err != nil {
		return false, err
	}
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return false, errors.New("cron slot id is required")
	}
	if hold <= 0 {
		hold = 24 * time.Hour
	}
	nowUTC := now.UTC()
	until := nowUTC.Add(hold)
	token := newToken(owner, trimmedID, nowUTC)
	query := `INSERT INTO jobs (id, type, payload, available_at, created_at, attempts, lease_owner, lease_token, lease_until) VALUES (` +
		s.p(1) + `, ` + s.p(2) + `, ` + s.p(3) + `, ` + s.p(4) + `, ` + s.p(5) + `, 1, ` + s.p(6) + `, ` + s.p(7) + `, ` + s.p(8) + `)`
	_, err := db.ExecContext(ctx, query, trimmedID, extCronJobType, payload, s.dbTime(until), s.dbTime(nowUTC), owner, token, s.dbTime(until))
	if err != nil {
		if database.IsUniqueViolation(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// PruneCronSlots removes expired extension cron slot rows created before olderThan.
func (s Store) PruneCronSlots(ctx context.Context, db database.Executor, olderThan time.Time) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `DELETE FROM jobs WHERE type = `+s.p(1)+` AND created_at < `+s.p(2), extCronJobType, s.dbTime(olderThan.UTC()))
	return err
}
