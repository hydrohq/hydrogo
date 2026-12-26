package contenttypes

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const MaxFavoritesPerOwner = 50

var (
	ErrFavoriteNotFound = errors.New("favorite not found")
	ErrFavoriteLimit    = errors.New("favorite limit reached")
	ErrInvalidFavorite  = errors.New("invalid favorite")
)

type Favorite struct {
	ID           string `json:"id"`
	TenantID     string `json:"-"`
	OwnerActor   string `json:"-"`
	Kind         string `json:"kind"`
	CollectionID string `json:"collection_id,omitempty"`
	TargetID     string `json:"target_id,omitempty"`
	Label        string `json:"label"`
	Path         string `json:"path"`
	Position     int    `json:"position"`
	CreatedAt    string `json:"created_at"`
}

type FavoriteStore struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s FavoriteStore) p(n int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s FavoriteStore) scope(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	sc, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return sc.TenantID, nil
}

func newFavoriteID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "fav_" + hex.EncodeToString(b[:])
}

func validateFavoriteInput(f *Favorite) error {
	f.Kind = strings.TrimSpace(strings.ToLower(f.Kind))
	switch f.Kind {
	case "record", "saved_view", "collection":
	default:
		return ErrInvalidFavorite
	}
	f.Label = strings.TrimSpace(f.Label)
	if f.Label == "" || len(f.Label) > 191 {
		return ErrInvalidFavorite
	}
	f.Path = strings.TrimSpace(f.Path)
	if !strings.HasPrefix(f.Path, "/") || strings.HasPrefix(f.Path, "//") || strings.ContainsAny(f.Path, "\x00\r\n\\") || len(f.Path) > 255 {
		return ErrInvalidFavorite
	}
	f.CollectionID = strings.TrimSpace(f.CollectionID)
	f.TargetID = strings.TrimSpace(f.TargetID)
	return nil
}

func (s FavoriteStore) List(ctx context.Context, owner string) ([]Favorite, error) {
	if s.DB == nil {
		return nil, database.ErrDatabaseRequired
	}
	if strings.TrimSpace(owner) == "" {
		return []Favorite{}, nil
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	var out []Favorite
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, func(qe database.QueryExecutor) error {
		q := fmt.Sprintf(`SELECT id, kind, collection_id, target_id, label, path, position, created_at
			FROM admin_favorites
			WHERE tenant_id = %s AND owner_actor = %s
			ORDER BY position ASC, created_at ASC`, s.p(1), s.p(2))
		rows, qErr := qe.QueryContext(ctx, q, tid, owner)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		out = make([]Favorite, 0)
		for rows.Next() {
			var f Favorite
			var createdRaw any
			if err := rows.Scan(&f.ID, &f.Kind, &f.CollectionID, &f.TargetID, &f.Label, &f.Path, &f.Position, &createdRaw); err != nil {
				return err
			}
			f.CreatedAt = scanSavedViewTimestamp(createdRaw)
			out = append(out, f)
		}
		return rows.Err()
	})
	return out, err
}

func (s FavoriteStore) Upsert(ctx context.Context, owner string, input Favorite) (Favorite, bool, error) {
	if s.DB == nil {
		return Favorite{}, false, database.ErrDatabaseRequired
	}
	if strings.TrimSpace(owner) == "" {
		return Favorite{}, false, ErrInvalidFavorite
	}
	if err := validateFavoriteInput(&input); err != nil {
		return Favorite{}, false, err
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return Favorite{}, false, err
	}
	var out Favorite
	var created bool
	err = database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		var existingID string
		var pos int
		var createdRaw any
		sel := fmt.Sprintf(`SELECT id, position, created_at FROM admin_favorites WHERE tenant_id = %s AND owner_actor = %s AND path = %s`,
			s.p(1), s.p(2), s.p(3))
		selErr := tx.QueryRowContext(ctx, sel, tid, owner, input.Path).Scan(&existingID, &pos, &createdRaw)
		if selErr == nil {
			upd := fmt.Sprintf(`UPDATE admin_favorites SET label = %s, kind = %s, collection_id = %s, target_id = %s WHERE id = %s AND tenant_id = %s AND owner_actor = %s`,
				s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7))
			if _, err := tx.ExecContext(ctx, upd, input.Label, input.Kind, input.CollectionID, input.TargetID, existingID, tid, owner); err != nil {
				return err
			}
			out = input
			out.ID = existingID
			out.Position = pos
			out.CreatedAt = scanSavedViewTimestamp(createdRaw)
			return nil
		}
		if !errors.Is(selErr, sql.ErrNoRows) {
			return selErr
		}
		var count int
		countQ := fmt.Sprintf(`SELECT COUNT(*) FROM admin_favorites WHERE tenant_id = %s AND owner_actor = %s`, s.p(1), s.p(2))
		if err := tx.QueryRowContext(ctx, countQ, tid, owner).Scan(&count); err != nil {
			return err
		}
		if count >= MaxFavoritesPerOwner {
			return ErrFavoriteLimit
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var tsArg any = now
		if s.Dialect == database.Postgres {
			tsArg = time.Now().UTC()
		}
		id := newFavoriteID()
		ins := fmt.Sprintf(`INSERT INTO admin_favorites (id, tenant_id, owner_actor, kind, collection_id, target_id, label, path, position, created_at)
			VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			s.p(1), s.p(2), s.p(3), s.p(4), s.p(5), s.p(6), s.p(7), s.p(8), s.p(9), s.p(10))
		if _, err := tx.ExecContext(ctx, ins, id, tid, owner, input.Kind, input.CollectionID, input.TargetID, input.Label, input.Path, count, tsArg); err != nil {
			return err
		}
		out = input
		out.ID = id
		out.Position = count
		out.CreatedAt = now
		created = true
		return nil
	})
	return out, created, err
}

func (s FavoriteStore) Delete(ctx context.Context, owner, id string) error {
	if s.DB == nil {
		return database.ErrDatabaseRequired
	}
	tid, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, func(tx database.Executor) error {
		del := fmt.Sprintf(`DELETE FROM admin_favorites WHERE id = %s AND tenant_id = %s AND owner_actor = %s`, s.p(1), s.p(2), s.p(3))
		res, err := tx.ExecContext(ctx, del, id, tid, owner)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrFavoriteNotFound
		}
		return nil
	})
}
