package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// RoleStore provides persistence for tenant-isolated custom roles and granular permissions.
type RoleStore struct {
	DB                 *sql.DB
	Dialect            database.Dialect
	RequireTenantScope bool
}

func (s RoleStore) p(position int) string {
	if s.Dialect == database.Postgres {
		return fmt.Sprintf("$%d", position)
	}
	return "?"
}

func (s RoleStore) tenant(ctx context.Context) (string, error) {
	if !s.RequireTenantScope {
		return "", nil
	}
	scope, err := tenant.Require(ctx)
	if err != nil {
		return "", err
	}
	return scope.TenantID, nil
}

func (s RoleStore) within(ctx context.Context, fn func(database.Executor) error) error {
	if s.DB == nil {
		return database.ErrDatabaseRequired
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).Within(ctx, fn)
}

func (s RoleStore) withinQuery(ctx context.Context, fn func(database.QueryExecutor) error) error {
	if s.DB == nil {
		return database.ErrDatabaseRequired
	}
	return database.NewTenantTransactor(s.DB, s.Dialect, s.RequireTenantScope).WithinQuery(ctx, fn)
}

func (s RoleStore) ListRoles(ctx context.Context) ([]auth.CustomRole, error) {
	tenantID, err := s.tenant(ctx)
	if err != nil {
		return nil, err
	}

	var roles []auth.CustomRole
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		query := `SELECT id, name, description, created_at, updated_at FROM hydro_roles WHERE tenant_id = ` + s.p(1) + ` ORDER BY name ASC` // #nosec G202 -- parameter placeholder is dialect-aware (? or $1)
		rows, queryErr := qExec.QueryContext(ctx, query, tenantID)
		if queryErr != nil {
			return queryErr
		}
		defer rows.Close()

		for rows.Next() {
			var r auth.CustomRole
			var created, updated string
			if scanErr := rows.Scan(&r.ID, &r.Name, &r.Description, &created, &updated); scanErr != nil {
				return scanErr
			}
			r.TenantID = tenantID
			r.CreatedAt = parseTime(created)
			r.UpdatedAt = parseTime(updated)
			roles = append(roles, r)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			return rowsErr
		}

		for i := range roles {
			perms, permErr := s.loadPermissionsExec(ctx, qExec, tenantID, roles[i].ID)
			if permErr != nil {
				return permErr
			}
			roles[i].Permissions = perms
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return roles, nil
}

func (s RoleStore) GetRole(ctx context.Context, id string) (auth.CustomRole, error) {
	tenantID, err := s.tenant(ctx)
	if err != nil {
		return auth.CustomRole{}, err
	}

	var r auth.CustomRole
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		query := `SELECT id, name, description, created_at, updated_at FROM hydro_roles WHERE tenant_id = ` + s.p(1) + ` AND id = ` + s.p(2)
		var created, updated string
		if scanErr := qExec.QueryRowContext(ctx, query, tenantID, id).Scan(&r.ID, &r.Name, &r.Description, &created, &updated); scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				return auth.ErrRoleNotFound
			}
			return scanErr
		}
		r.TenantID = tenantID
		r.CreatedAt = parseTime(created)
		r.UpdatedAt = parseTime(updated)
		perms, permErr := s.loadPermissionsExec(ctx, qExec, tenantID, id)
		if permErr != nil {
			return permErr
		}
		r.Permissions = perms
		return nil
	})
	if err != nil {
		return auth.CustomRole{}, err
	}
	return r, nil
}

func (s RoleStore) SaveRole(ctx context.Context, role auth.CustomRole) error {
	tenantID, err := s.tenant(ctx)
	if err != nil {
		return err
	}

	id := strings.TrimSpace(strings.ToLower(role.ID))
	name := strings.TrimSpace(role.Name)
	if !auth.ValidCustomRoleName(id) || name == "" {
		return auth.ErrRoleInvalid
	}

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)

	return s.within(ctx, func(tx database.Executor) error {
		var insertRole string
		if s.Dialect == database.Postgres {
			insertRole = `INSERT INTO hydro_roles (tenant_id, id, name, description, created_at, updated_at) 
				VALUES ($1, $2, $3, $4, $5, $6) 
				ON CONFLICT (tenant_id, id) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description, updated_at = EXCLUDED.updated_at`
		} else if s.Dialect == database.MySQL {
			insertRole = `INSERT INTO hydro_roles (tenant_id, id, name, description, created_at, updated_at) 
				VALUES (?, ?, ?, ?, ?, ?) 
				ON DUPLICATE KEY UPDATE name = VALUES(name), description = VALUES(description), updated_at = VALUES(updated_at)`
		} else {
			insertRole = `INSERT INTO hydro_roles (tenant_id, id, name, description, created_at, updated_at) 
				VALUES (?, ?, ?, ?, ?, ?) 
				ON CONFLICT(tenant_id, id) DO UPDATE SET name = excluded.name, description = excluded.description, updated_at = excluded.updated_at`
		}

		if _, execErr := tx.ExecContext(ctx, insertRole, tenantID, id, name, role.Description, nowStr, nowStr); execErr != nil {
			return execErr
		}

		deletePerms := `DELETE FROM hydro_role_permissions WHERE tenant_id = ` + s.p(1) + ` AND role_id = ` + s.p(2) // #nosec G202 -- parameter placeholder is dialect-aware (? or $1)
		if _, execErr := tx.ExecContext(ctx, deletePerms, tenantID, id); execErr != nil {
			return execErr
		}

		for _, perm := range role.Permissions {
			res := strings.TrimSpace(perm.Resource)
			act := strings.TrimSpace(perm.Action)
			if res == "" || act == "" {
				continue
			}

			insertPerm := `INSERT INTO hydro_role_permissions (tenant_id, role_id, resource, action) VALUES (` + s.p(1) + `, ` + s.p(2) + `, ` + s.p(3) + `, ` + s.p(4) + `)` // #nosec G202 -- parameter placeholder is dialect-aware (? or $1)
			if _, execErr := tx.ExecContext(ctx, insertPerm, tenantID, id, res, act); execErr != nil {
				return execErr
			}
		}
		return nil
	})
}

func (s RoleStore) DeleteRole(ctx context.Context, id string) error {
	tenantID, err := s.tenant(ctx)
	if err != nil {
		return err
	}

	return s.within(ctx, func(exec database.Executor) error {
		query := `DELETE FROM hydro_roles WHERE tenant_id = ` + s.p(1) + ` AND id = ` + s.p(2) // #nosec G202 -- parameter placeholder is dialect-aware (? or $1)
		res, execErr := exec.ExecContext(ctx, query, tenantID, id)
		if execErr != nil {
			return execErr
		}
		rows, _ := res.RowsAffected()
		if rows == 0 {
			return auth.ErrRoleNotFound
		}
		return nil
	})
}

func (s RoleStore) loadPermissionsExec(ctx context.Context, qExec database.QueryExecutor, tenantID, roleID string) ([]auth.RolePermission, error) {
	query := `SELECT resource, action FROM hydro_role_permissions WHERE tenant_id = ` + s.p(1) + ` AND role_id = ` + s.p(2) + ` ORDER BY resource ASC, action ASC` // #nosec G202 -- parameter placeholder is dialect-aware (? or $1)
	rows, err := qExec.QueryContext(ctx, query, tenantID, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var perms []auth.RolePermission
	for rows.Next() {
		var p auth.RolePermission
		if err := rows.Scan(&p.Resource, &p.Action); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}

	return perms, rows.Err()
}
