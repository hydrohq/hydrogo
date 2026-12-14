package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/push"
)

func (s Store) UpsertDevice(ctx context.Context, dev push.Device) (push.Device, error) {
	if err := dev.NormalizeAndValidate(); err != nil {
		return push.Device{}, err
	}
	var out push.Device
	err := s.within(ctx, func(tx Store) error {
		scope, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		var nowArg any = now.Format(time.RFC3339Nano)
		if tx.Dialect != database.SQLite {
			nowArg = now
		}
		keys := strings.TrimSpace(string(dev.Keys))
		if keys == "" {
			keys = "{}"
		}
		dev.TenantID = scope
		dev.LastSeenAt = now
		dev.CreatedAt = now
		dev.DisabledAt = nil

		// Replace any disabled or prior registration on the same (tenant, platform, token).
		if _, err := tx.DB.ExecContext(ctx,
			"DELETE FROM push_devices WHERE tenant_id="+tx.p(1)+" AND platform="+tx.p(2)+" AND token="+tx.p(3),
			scope, string(dev.Platform), dev.Token,
		); err != nil {
			return err
		}
		q := `INSERT INTO push_devices
			(id, tenant_id, principal_type, principal_id, platform, token, device_name, keys_json, last_seen_at, disabled_at, created_at)
			VALUES (` + tx.p(1) + `,` + tx.p(2) + `,` + tx.p(3) + `,` + tx.p(4) + `,` + tx.p(5) + `,` + tx.p(6) + `,` + tx.p(7) + `,` + tx.p(8) + `,` + tx.p(9) + `,NULL,` + tx.p(10) + `)`
		if _, err := tx.DB.ExecContext(ctx, q,
			dev.ID, scope, dev.PrincipalType, dev.PrincipalID, string(dev.Platform), dev.Token,
			dev.DeviceName, keys, nowArg, nowArg,
		); err != nil {
			return err
		}
		out = dev
		return nil
	})
	return out, err
}

func (s Store) ListDevices(ctx context.Context, principalType, principalID string) ([]push.Device, error) {
	var out []push.Device
	err := s.within(ctx, func(tx Store) error {
		queryer, ok := tx.DB.(database.QueryExecutor)
		if !ok {
			return errors.New("push device store is unavailable")
		}
		scope, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		query := `SELECT id, tenant_id, principal_type, principal_id, platform, token, device_name, keys_json, last_seen_at, disabled_at, created_at
			FROM push_devices
			WHERE tenant_id=` + tx.p(1) + ` AND principal_type=` + tx.p(2) + ` AND principal_id=` + tx.p(3) + ` AND disabled_at IS NULL
			ORDER BY last_seen_at DESC, created_at DESC`
		rows, err := queryer.QueryContext(ctx, query, scope, strings.TrimSpace(principalType), strings.TrimSpace(principalID))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var dev push.Device
			var platformRaw, keysRaw string
			var lastSeenRaw, disabledRaw, createdRaw any
			if err := rows.Scan(
				&dev.ID, &dev.TenantID, &dev.PrincipalType, &dev.PrincipalID,
				&platformRaw, &dev.Token, &dev.DeviceName, &keysRaw,
				&lastSeenRaw, &disabledRaw, &createdRaw,
			); err != nil {
				return err
			}
			dev.Platform = push.DevicePlatform(platformRaw)
			if keysRaw != "" {
				dev.Keys = json.RawMessage(keysRaw)
			}
			if dev.LastSeenAt, err = parseDeviceTime(lastSeenRaw); err != nil {
				return err
			}
			if dev.CreatedAt, err = parseDeviceTime(createdRaw); err != nil {
				return err
			}
			if disabledRaw != nil {
				if dt, parseErr := parseDeviceTime(disabledRaw); parseErr == nil && !dt.IsZero() {
					dev.DisabledAt = &dt
				}
			}
			out = append(out, dev)
		}
		return rows.Err()
	})
	return out, err
}

func (s Store) DeleteDevice(ctx context.Context, principalType, principalID, id string) error {
	return s.within(ctx, func(tx Store) error {
		scope, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		res, err := tx.DB.ExecContext(ctx,
			"DELETE FROM push_devices WHERE tenant_id="+tx.p(1)+" AND principal_type="+tx.p(2)+" AND principal_id="+tx.p(3)+" AND id="+tx.p(4),
			scope, strings.TrimSpace(principalType), strings.TrimSpace(principalID), strings.TrimSpace(id),
		)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err == nil && affected == 0 {
			return push.ErrDeviceNotFound
		}
		return nil
	})
}

func (s Store) DisableDevice(ctx context.Context, id string) error {
	return s.within(ctx, func(tx Store) error {
		scope, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		_, err = tx.DB.ExecContext(ctx,
			"UPDATE push_devices SET disabled_at="+tx.p(1)+" WHERE tenant_id="+tx.p(2)+" AND id="+tx.p(3),
			tx.dbNow(), scope, strings.TrimSpace(id),
		)
		return err
	})
}

func parseDeviceTime(raw any) (time.Time, error) {
	switch v := raw.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return v.UTC(), nil
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999"} {
			if t, err := time.Parse(layout, v); err == nil {
				return t.UTC(), nil
			}
		}
		return time.Time{}, fmt.Errorf("unsupported time %q", v)
	case []byte:
		return parseDeviceTime(string(v))
	default:
		if errors.Is(sql.ErrNoRows, nil) {
			return time.Time{}, nil
		}
		return time.Time{}, fmt.Errorf("unsupported time type %T", raw)
	}
}
