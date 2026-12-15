package contenttypes

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const MaxSavedViewsPerOwner = 50

var (
	ErrSavedViewNotFound = errors.New("saved view not found")
	ErrSavedViewLimit    = errors.New("saved view limit reached")
)

// SavedViewFilterRule is one structured condition saved inside a view.
type SavedViewFilterRule struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// SavedViewConfig stores the filters, sort order, visible columns, and publication status of a list view.
type SavedViewConfig struct {
	Filters []SavedViewFilterRule `json:"filters,omitempty"`
	Sort    string                `json:"sort,omitempty"`
	Columns []string              `json:"columns,omitempty"`
	Status  string                `json:"status,omitempty"`
}

// SavedView is a persisted per-user or team-shared collection list preset.
type SavedView struct {
	ID           string          `json:"id"`
	TenantID     string          `json:"-"`
	CollectionID string          `json:"collection_id"`
	OwnerActor   string          `json:"owner_actor,omitempty"`
	IsOwner      bool            `json:"is_owner"`
	Name         string          `json:"name"`
	Shared       bool            `json:"shared"`
	Config       SavedViewConfig `json:"config"`
	CreatedAt    string          `json:"created_at"`
	UpdatedAt    string          `json:"updated_at"`
}

// SavedViewStore persists per-user and shared collection views with tenant/RLS scoping.
type SavedViewStore struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s SavedViewStore) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s SavedViewStore) boolArg(v bool) any {
	if s.Dialect == database.Postgres {
		return v
	}
	if v {
		return 1
	}
	return 0
}

func (s SavedViewStore) scope(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	sc, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return sc.TenantID, nil
}

func newSavedViewID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "sv_" + hex.EncodeToString(b[:])
}

func scanSavedViewTimestamp(raw any) string {
	switch v := raw.(type) {
	case time.Time:
		return v.UTC().Format(time.RFC3339)
	case string:
		return strings.TrimSpace(v)
	case []byte:
		return strings.TrimSpace(string(v))
	default:
		return ""
	}
}

func scanSavedViewBool(raw any) bool {
	switch v := raw.(type) {
	case bool:
		return v
	case int64:
		return v != 0
	case int:
		return v != 0
	case uint64:
		return v != 0
	case []byte:
		s := strings.TrimSpace(strings.ToLower(string(v)))
		return s == "1" || s == "true" || s == "t"
	case string:
		s := strings.TrimSpace(strings.ToLower(v))
		return s == "1" || s == "true" || s == "t"
	default:
		return false
	}
}

// List returns the views owned by actor plus any shared views for collectionID.
func (s SavedViewStore) List(ctx context.Context, collectionID, actor string) ([]SavedView, error) {
	if s.DB == nil {
		return nil, database.ErrDatabaseRequired
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	var out []SavedView
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(qe database.QueryExecutor) error {
		var rows *sql.Rows
		var qErr error
		if actor == "" {
			q := fmt.Sprintf(`SELECT id, tenant_id, collection_id, owner_actor, name, shared, config_json, created_at, updated_at
				FROM admin_saved_views
				WHERE tenant_id = %s AND collection_id = %s AND shared = %s
				ORDER BY created_at ASC`, s.p(1), s.p(2), s.p(3))
			rows, qErr = qe.QueryContext(ctx, q, tid, collectionID, s.boolArg(true))
		} else {
			q := fmt.Sprintf(`SELECT id, tenant_id, collection_id, owner_actor, name, shared, config_json, created_at, updated_at
				FROM admin_saved_views
				WHERE tenant_id = %s AND collection_id = %s AND (owner_actor = %s OR shared = %s)
				ORDER BY created_at ASC`, s.p(1), s.p(2), s.p(3), s.p(4))
			rows, qErr = qe.QueryContext(ctx, q, tid, collectionID, actor, s.boolArg(true))
		}
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			v, scanErr := scanSavedViewRow(rows, actor)
			if scanErr != nil {
				return scanErr
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	if out == nil {
		out = []SavedView{}
	}
	return out, err
}

func scanSavedViewRow(scanner interface{ Scan(...any) error }, callerActor string) (SavedView, error) {
	var v SavedView
	var sharedRaw any
	var cfgRaw string
	var createdRaw, updatedRaw any
	if err := scanner.Scan(
		&v.ID, &v.TenantID, &v.CollectionID, &v.OwnerActor,
		&v.Name, &sharedRaw, &cfgRaw, &createdRaw, &updatedRaw,
	); err != nil {
		return SavedView{}, err
	}
	v.Shared = scanSavedViewBool(sharedRaw)
	v.IsOwner = callerActor != "" && v.OwnerActor == callerActor
	v.CreatedAt = scanSavedViewTimestamp(createdRaw)
	v.UpdatedAt = scanSavedViewTimestamp(updatedRaw)
	if strings.TrimSpace(cfgRaw) != "" {
		if err := json.Unmarshal([]byte(cfgRaw), &v.Config); err != nil {
			return SavedView{}, fmt.Errorf("decode saved view config: %w", err)
		}
	}
	return v, nil
}

// Create inserts a new saved view for owner_actor within the tenant and collection cap.
func (s SavedViewStore) Create(ctx context.Context, view SavedView) (SavedView, error) {
	if s.DB == nil {
		return SavedView{}, database.ErrDatabaseRequired
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return SavedView{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	view.TenantID = tid
	if view.ID == "" {
		view.ID = newSavedViewID()
	}
	view.CreatedAt = now
	view.UpdatedAt = now
	view.IsOwner = true
	cfgBytes, err := json.Marshal(view.Config)
	if err != nil {
		return SavedView{}, err
	}
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		var count int
		countQ := fmt.Sprintf(`SELECT COUNT(*) FROM admin_saved_views WHERE tenant_id = %s AND collection_id = %s AND owner_actor = %s`,
			s.p(1), s.p(2), s.p(3))
		if err := tx.QueryRowContext(ctx, countQ, tid, view.CollectionID, view.OwnerActor).Scan(&count); err != nil {
			return err
		}
		if count >= MaxSavedViewsPerOwner {
			return ErrSavedViewLimit
		}
		insQ := fmt.Sprintf(`INSERT INTO admin_saved_views
			(id, tenant_id, collection_id, owner_actor, name, shared, config_json, created_at, updated_at)
			VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8), s.p(9))
		_, execErr := tx.ExecContext(ctx, insQ,
			view.ID, view.TenantID, view.CollectionID, view.OwnerActor,
			view.Name, s.boolArg(view.Shared), string(cfgBytes), view.CreatedAt, view.UpdatedAt,
		)
		return execErr
	})
	if err != nil {
		return SavedView{}, err
	}
	return view, nil
}

// Update modifies a saved view owned by actor.
func (s SavedViewStore) Update(ctx context.Context, id, collectionID, actor, name string, shared bool, cfg SavedViewConfig) (SavedView, error) {
	if s.DB == nil {
		return SavedView{}, database.ErrDatabaseRequired
	}
	if actor == "" {
		return SavedView{}, ErrSavedViewNotFound
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return SavedView{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cfgBytes, err := json.Marshal(cfg)
	if err != nil {
		return SavedView{}, err
	}
	var updated SavedView
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		updQ := fmt.Sprintf(`UPDATE admin_saved_views
			SET name = %s, shared = %s, config_json = %s, updated_at = %s
			WHERE id = %s AND tenant_id = %s AND collection_id = %s AND owner_actor = %s`,
			s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8))
		// Do not infer not-found from RowsAffected: MySQL reports 0 when a PATCH
		// writes the same values. The SELECT below is authoritative.
		if _, execErr := tx.ExecContext(ctx, updQ,
			name, s.boolArg(shared), string(cfgBytes), now,
			id, tid, collectionID, actor,
		); execErr != nil {
			return execErr
		}
		selQ := fmt.Sprintf(`SELECT id, tenant_id, collection_id, owner_actor, name, shared, config_json, created_at, updated_at
			FROM admin_saved_views
			WHERE id = %s AND tenant_id = %s AND collection_id = %s AND owner_actor = %s`,
			s.p(1), s.p(2), s.p(3), s.p(4))
		row := tx.QueryRowContext(ctx, selQ, id, tid, collectionID, actor)
		v, scanErr := scanSavedViewRow(row, actor)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrSavedViewNotFound
		}
		if scanErr != nil {
			return scanErr
		}
		updated = v
		return nil
	})
	if err != nil {
		return SavedView{}, err
	}
	return updated, nil
}

// Delete removes a saved view owned by actor.
func (s SavedViewStore) Delete(ctx context.Context, id, collectionID, actor string) error {
	if s.DB == nil {
		return database.ErrDatabaseRequired
	}
	if actor == "" {
		return ErrSavedViewNotFound
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		delQ := fmt.Sprintf(`DELETE FROM admin_saved_views WHERE id = %s AND tenant_id = %s AND collection_id = %s AND owner_actor = %s`,
			s.p(1), s.p(2), s.p(3), s.p(4))
		res, execErr := tx.ExecContext(ctx, delQ, id, tid, collectionID, actor)
		if execErr != nil {
			return execErr
		}
		if n, nErr := res.RowsAffected(); nErr == nil && n == 0 {
			return ErrSavedViewNotFound
		}
		return nil
	})
}
