package sqlstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type Store struct{ Dialect database.Dialect }

// bound runs fn with db bound to the request tenant for PostgreSQL row-level
// security: the scope's tenant when the context has one, the single-tenant
// partition otherwise. A db that cannot begin transactions (an open *sql.Tx)
// is used as is; its caller already bound it.
func (s Store) bound(ctx context.Context, db database.Executor, fn func(database.Executor) error) error {
	handle, ok := db.(database.DB)
	if s.Dialect != database.Postgres || !ok {
		return fn(db)
	}
	_, scopeErr := tenant.FromContext(ctx)
	return database.NewTenantTransactor(handle, s.Dialect, scopeErr == nil).Within(ctx, fn)
}

// boundQuery is bound for callbacks that read rows.
func (s Store) boundQuery(ctx context.Context, db database.Executor, fn func(database.QueryExecutor) error) error {
	return s.bound(ctx, db, func(exec database.Executor) error {
		queryer, ok := exec.(database.QueryExecutor)
		if !ok {
			return errors.New("admin studio query requires a query executor")
		}
		return fn(queryer)
	})
}

type Notification struct {
	ID, Title, Message, TargetPath string
	CreatedAt                      time.Time
	Read                           bool
}

func (s Store) weeklyDigestStats(ctx context.Context, db database.QueryExecutor, start, end time.Time, analyticsEnabled bool, membersEnabled ...bool) (adminstudio.WeeklyDigestStats, error) {
	if err := database.RequireExecutor(db); err != nil {
		return adminstudio.WeeklyDigestStats{}, err
	}
	tenantID := ""
	if scope, err := tenant.FromContext(ctx); err == nil {
		tenantID = scope.TenantID
	}
	stats := adminstudio.WeeklyDigestStats{}
	startValue, endValue := s.dbTimeValue(start), s.dbTimeValue(end)
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM form_inbox WHERE tenant_id="+s.p(1)+" AND deleted_at IS NULL AND created_at>="+s.p(2)+" AND created_at<"+s.p(3), tenantID, startValue, endValue).Scan(&stats.NewLeads); err != nil {
		return stats, err
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM form_inbox WHERE tenant_id="+s.p(1)+" AND deleted_at IS NULL AND lead_status IN ('new','contacted')", tenantID).Scan(&stats.UnresolvedLeads); err != nil {
		return stats, err
	}
	if analyticsEnabled {
		fromDay, toDay := start.UTC().Format("2006-01-02"), end.UTC().Format("2006-01-02")
		for _, metric := range []struct {
			name   string
			target *int64
		}{{"page", &stats.TotalVisits}, {"unique_visitors", &stats.UniqueVisitors}} {
			if err := db.QueryRowContext(ctx, "SELECT COALESCE(SUM(event_count),0) FROM analytics_daily_stats WHERE tenant_id="+s.p(1)+" AND metric="+s.p(2)+" AND day>="+s.p(3)+" AND day<"+s.p(4), tenantID, metric.name, fromDay, toDay).Scan(metric.target); err != nil {
				return stats, err
			}
		}
		pages, err := db.QueryContext(ctx, "SELECT dimension,SUM(event_count) FROM analytics_daily_stats WHERE tenant_id="+s.p(1)+" AND metric='page' AND day>="+s.p(2)+" AND day<"+s.p(3)+" GROUP BY dimension ORDER BY SUM(event_count) DESC,dimension LIMIT 3", tenantID, fromDay, toDay)
		if err != nil {
			return stats, err
		}
		for pages.Next() {
			var item adminstudio.PageCount
			if err := pages.Scan(&item.Path, &item.Count); err != nil {
				_ = pages.Close()
				return stats, err
			}
			stats.TopPages = append(stats.TopPages, item)
		}
		if err := pages.Err(); err != nil {
			_ = pages.Close()
			return stats, err
		}
		_ = pages.Close()
		rows, err := db.QueryContext(ctx, "SELECT dimension,SUM(event_count) FROM analytics_daily_stats WHERE tenant_id="+s.p(1)+" AND metric='referrer' AND day>="+s.p(2)+" AND day<"+s.p(3)+" GROUP BY dimension ORDER BY SUM(event_count) DESC,dimension LIMIT 5", tenantID, start.Format("2006-01-02"), end.Format("2006-01-02"))
		if err != nil {
			return stats, err
		}
		defer rows.Close()
		for rows.Next() {
			var item adminstudio.ReferrerCount
			if err := rows.Scan(&item.Host, &item.Count); err != nil {
				return stats, err
			}
			stats.TopReferrers = append(stats.TopReferrers, item)
		}
		if err := rows.Err(); err != nil {
			return stats, err
		}
	}
	if len(membersEnabled) > 0 && membersEnabled[0] {
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM members WHERE tenant_id="+s.p(1)+" AND created_at>="+s.p(2)+" AND created_at<"+s.p(3), tenantID, startValue, endValue).Scan(&stats.NewMembers); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

var ErrInvalid = errors.New("invalid notification request")

func (s Store) Add(ctx context.Context, db database.Executor, userID, title, message, target string) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	if userID == "" || len(title) > 160 || len(message) > 1000 || !safeTarget(target) {
		return ErrInvalid
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return err
	}
	id := hex.EncodeToString(idBytes)
	tenantID := ""
	if scope, err := tenant.FromContext(ctx); err == nil {
		tenantID = scope.TenantID
	}
	return s.bound(ctx, db, func(exec database.Executor) error {
		_, err := exec.ExecContext(ctx, "INSERT INTO admin_notifications (id,tenant_id,user_id,title,message,target_path) VALUES ("+s.p(1)+","+s.p(2)+","+s.p(3)+","+s.p(4)+","+s.p(5)+","+s.p(6)+")", id, tenantID, userID, title, message, target)
		return err
	})
}

func (s Store) list(ctx context.Context, db database.QueryExecutor, userID string, limit int) ([]Notification, error) {
	if err := database.RequireExecutor(db); err != nil {
		return nil, err
	}
	if userID == "" || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	query := "SELECT id,title,message,target_path,created_at,read_at FROM admin_notifications WHERE user_id=" + s.p(1) + " AND dismissed_at IS NULL"
	args := []any{userID}
	if scope, err := tenant.FromContext(ctx); err == nil {
		query += " AND tenant_id=" + s.p(2)
		args = append(args, scope.TenantID)
	} else {
		query += " AND tenant_id = ''"
	}
	query += " ORDER BY created_at DESC LIMIT " + s.p(len(args)+1)
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Notification, 0, limit)
	for rows.Next() {
		var item Notification
		var created any
		var read any
		if err := rows.Scan(&item.ID, &item.Title, &item.Message, &item.TargetPath, &created, &read); err != nil {
			return nil, err
		}
		switch value := created.(type) {
		case time.Time:
			item.CreatedAt = value
		case string:
			item.CreatedAt, _ = time.Parse(time.RFC3339Nano, value)
		case []byte:
			item.CreatedAt, _ = time.Parse(time.RFC3339Nano, string(value))
		}
		item.Read = read != nil
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s Store) markAllRead(ctx context.Context, db database.Executor, userID string) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	if userID == "" {
		return ErrInvalid
	}
	query := "UPDATE admin_notifications SET read_at=" + s.p(1) + " WHERE user_id=" + s.p(2) + " AND read_at IS NULL AND dismissed_at IS NULL"
	args := []any{s.dbTimeValue(time.Now().UTC()), userID}
	if scope, err := tenant.FromContext(ctx); err == nil {
		query += " AND tenant_id=" + s.p(3)
		args = append(args, scope.TenantID)
	} else {
		query += " AND tenant_id = ''"
	}
	_, err := db.ExecContext(ctx, query, args...)
	return err
}

func (s Store) dismiss(ctx context.Context, db database.Executor, userID, id string) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	if userID == "" || id == "" {
		return ErrInvalid
	}
	query := "UPDATE admin_notifications SET dismissed_at=" + s.p(1) + " WHERE id=" + s.p(2) + " AND user_id=" + s.p(3)
	args := []any{s.dbTimeValue(time.Now().UTC()), id, userID}
	if scope, err := tenant.FromContext(ctx); err == nil {
		query += " AND tenant_id=" + s.p(4)
		args = append(args, scope.TenantID)
	} else {
		query += " AND tenant_id = ''"
	}
	_, err := db.ExecContext(ctx, query, args...)
	return err
}

func (s Store) unreadCount(ctx context.Context, db database.Executor, userID string) (int, error) {
	if database.RequireExecutor(db) != nil || userID == "" {
		return 0, ErrInvalid
	}
	query := "SELECT COUNT(*) FROM admin_notifications WHERE user_id=" + s.p(1) + " AND read_at IS NULL AND dismissed_at IS NULL"
	args := []any{userID}
	if scope, err := tenant.FromContext(ctx); err == nil {
		query += " AND tenant_id=" + s.p(2)
		args = append(args, scope.TenantID)
	} else {
		query += " AND tenant_id = ''"
	}
	var count int
	err := db.QueryRowContext(ctx, query, args...).Scan(&count)
	return count, err
}

func (s Store) SetDigestPreference(ctx context.Context, db database.Executor, userID, timezone string, enabled bool) error {
	return s.SetDigestPreferenceWithFrequency(ctx, db, userID, timezone, string(adminstudio.DigestWeekly), enabled)
}

func (s Store) setDigestPreferenceWithFrequency(ctx context.Context, db database.Executor, userID, timezone, frequency string, enabled bool) error {
	if err := database.RequireExecutor(db); err != nil {
		return err
	}
	if userID == "" {
		return ErrInvalid
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return ErrInvalid
	}
	if frequency != string(adminstudio.DigestWeekly) && frequency != string(adminstudio.DigestMonthly) {
		return ErrInvalid
	}
	tenantID := ""
	if scope, err := tenant.FromContext(ctx); err == nil {
		tenantID = scope.TenantID
	}
	if s.Dialect == database.MySQL {
		query := "INSERT INTO admin_digest_preferences (tenant_id,user_id,enabled,timezone,frequency) VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE enabled=VALUES(enabled),timezone=VALUES(timezone),frequency=VALUES(frequency),updated_at=CURRENT_TIMESTAMP(6)"
		_, err := db.ExecContext(ctx, query, tenantID, userID, enabled, timezone, frequency)
		return err
	}
	query := "INSERT INTO admin_digest_preferences (tenant_id,user_id,enabled,timezone,frequency) VALUES (" + s.p(1) + "," + s.p(2) + "," + s.p(3) + "," + s.p(4) + "," + s.p(5) + ") ON CONFLICT (tenant_id,user_id) DO UPDATE SET enabled=excluded.enabled,timezone=excluded.timezone,frequency=excluded.frequency,updated_at=" + s.p(6)
	_, err := db.ExecContext(ctx, query, tenantID, userID, enabled, timezone, frequency, s.dbTimeValue(time.Now().UTC()))
	return err
}

func (s Store) DigestPreferences(ctx context.Context, db database.QueryExecutor) ([]adminstudio.DigestPreference, error) {
	return s.DigestPreferencesAfter(ctx, db, "", 500)
}

func (s Store) digestPreferencesAfter(ctx context.Context, db database.QueryExecutor, after string, limit int) ([]adminstudio.DigestPreference, error) {
	if err := database.RequireExecutor(db); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 500 {
		return nil, ErrInvalid
	}
	query := "SELECT user_id,timezone,frequency,last_sent_week FROM admin_digest_preferences WHERE enabled="
	if s.Dialect == database.Postgres {
		query += "TRUE"
	} else {
		query += "1"
	}
	args := make([]any, 0, 3)
	if scope, err := tenant.FromContext(ctx); err == nil {
		args = append(args, scope.TenantID)
		query += " AND tenant_id=" + s.p(len(args))
	}
	if _, err := tenant.FromContext(ctx); err != nil {
		query += " AND tenant_id=''"
	}
	args = append(args, after)
	query += " AND user_id>" + s.p(len(args)) + " ORDER BY user_id LIMIT " + s.p(len(args)+1)
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]adminstudio.DigestPreference, 0, limit)
	for rows.Next() {
		var item adminstudio.DigestPreference
		if err := rows.Scan(&item.UserID, &item.Timezone, &item.Frequency, &item.LastSentPeriod); err != nil {
			return nil, err
		}
		if _, err := time.LoadLocation(item.Timezone); err == nil {
			items = append(items, item)
		}
	}
	return items, rows.Err()
}

func (s Store) digestPreferenceDetailsFor(ctx context.Context, db database.Executor, userID string) (bool, string, string, error) {
	if err := database.RequireExecutor(db); err != nil {
		return false, "UTC", string(adminstudio.DigestMonthly), err
	}
	tenantID := ""
	if scope, err := tenant.FromContext(ctx); err == nil {
		tenantID = scope.TenantID
	}
	var enabled bool
	var timezone string
	frequency := string(adminstudio.DigestMonthly)
	err := db.QueryRowContext(ctx, "SELECT enabled,timezone,frequency FROM admin_digest_preferences WHERE tenant_id="+s.p(1)+" AND user_id="+s.p(2), tenantID, userID).Scan(&enabled, &timezone, &frequency)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "UTC", string(adminstudio.DigestMonthly), nil
	}
	return enabled, timezone, frequency, err
}

// ClaimDigestWeek must run in the same transaction as mail-spool insertion.
// A repeated scheduler tick or a second process then cannot enqueue duplicates.
func (s Store) ClaimDigestWeek(ctx context.Context, tx database.Executor, userID, week string) (bool, error) {
	if err := database.RequireExecutor(tx); err != nil {
		return false, err
	}
	if userID == "" || (len(week) != 10 && len(week) != 7) {
		return false, ErrInvalid
	}
	tenantID := ""
	if scope, err := tenant.FromContext(ctx); err == nil {
		tenantID = scope.TenantID
	}
	result, err := tx.ExecContext(ctx, "UPDATE admin_digest_preferences SET last_sent_week="+s.p(1)+",updated_at="+s.p(2)+" WHERE tenant_id="+s.p(3)+" AND user_id="+s.p(4)+" AND enabled="+s.boolean(true)+" AND last_sent_week<>"+s.p(5), week, time.Now().UTC(), tenantID, userID, week)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}

func (s Store) boolean(value bool) string {
	if s.Dialect == database.Postgres {
		if value {
			return "TRUE"
		}
		return "FALSE"
	}
	if value {
		return "1"
	}
	return "0"
}
func (s Store) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}
func (s Store) dbTimeValue(t time.Time) any {
	t = t.UTC()
	if s.Dialect == database.SQLite {
		return t.Format(time.RFC3339Nano)
	}
	return t
}
func safeTarget(value string) bool {
	return len(value) > 0 && value[0] == '/' && (len(value) == 1 || (value[1] != '/' && value[1] != '\\'))
}

// The exported methods below bind db to the request tenant (see bound) and
// delegate to the unexported implementations above.

func (s Store) WeeklyDigestStats(ctx context.Context, db database.QueryExecutor, start, end time.Time, analyticsEnabled bool, membersEnabled ...bool) (stats adminstudio.WeeklyDigestStats, err error) {
	err = s.boundQuery(ctx, db, func(q database.QueryExecutor) error {
		var e error
		stats, e = s.weeklyDigestStats(ctx, q, start, end, analyticsEnabled, membersEnabled...)
		return e
	})
	return stats, err
}

func (s Store) List(ctx context.Context, db database.QueryExecutor, userID string, limit int) (items []Notification, err error) {
	err = s.boundQuery(ctx, db, func(q database.QueryExecutor) error {
		var e error
		items, e = s.list(ctx, q, userID, limit)
		return e
	})
	return items, err
}

func (s Store) MarkAllRead(ctx context.Context, db database.Executor, userID string) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.markAllRead(ctx, exec, userID) })
}

func (s Store) Dismiss(ctx context.Context, db database.Executor, userID, id string) error {
	return s.bound(ctx, db, func(exec database.Executor) error { return s.dismiss(ctx, exec, userID, id) })
}

func (s Store) UnreadCount(ctx context.Context, db database.Executor, userID string) (count int, err error) {
	err = s.bound(ctx, db, func(exec database.Executor) error {
		var e error
		count, e = s.unreadCount(ctx, exec, userID)
		return e
	})
	return count, err
}

func (s Store) SetDigestPreferenceWithFrequency(ctx context.Context, db database.Executor, userID, timezone, frequency string, enabled bool) error {
	return s.bound(ctx, db, func(exec database.Executor) error {
		return s.setDigestPreferenceWithFrequency(ctx, exec, userID, timezone, frequency, enabled)
	})
}

func (s Store) DigestPreferencesAfter(ctx context.Context, db database.QueryExecutor, after string, limit int) (prefs []adminstudio.DigestPreference, err error) {
	err = s.boundQuery(ctx, db, func(q database.QueryExecutor) error {
		var e error
		prefs, e = s.digestPreferencesAfter(ctx, q, after, limit)
		return e
	})
	return prefs, err
}

func (s Store) DigestPreferenceDetailsFor(ctx context.Context, db database.Executor, userID string) (enabled bool, timezone, frequency string, err error) {
	err = s.bound(ctx, db, func(exec database.Executor) error {
		var e error
		enabled, timezone, frequency, e = s.digestPreferenceDetailsFor(ctx, exec, userID)
		return e
	})
	return enabled, timezone, frequency, err
}
