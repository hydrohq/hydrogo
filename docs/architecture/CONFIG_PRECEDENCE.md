# Configuration and settings precedence

HydroGo merges operator configuration in one deterministic order. A higher
tier always wins, and a locked value is never silently overwritten by a
deploy.

## Site settings

Admin-managed site settings (`site_settings` in the database) resolve in this
order, lowest to highest:

| Tier | Source | Where it is set |
| --- | --- | --- |
| 1 | App Pack default | Blueprint or code default |
| 2 | Database | Admin UI (`PUT /api/v1/admin/site/settings`) |
| 3 | `config.yaml` | `site_settings:` map |
| 4 | Environment | `HYDRO_SITE_SETTINGS` JSON object |

Example:

```yaml
site_settings:
  site.name: "Acme"
  admin.brand_color: "#1f6feb"
```

```sh
HYDRO_SITE_SETTINGS='{"site.name":"Acme Env"}'
```

The environment wins over the file when both pin the same key.

### Locked values

Any key fixed by tier 3 or 4 is reported as locked:

- `GET /api/v1/admin/site/settings` adds `locked_by_config: true` and
  `locked_by: "config.yaml" | "env"` and returns the pinned effective value.
- `PUT /api/v1/admin/site/settings` answers `409 Conflict` when the request
  touches a pinned key. The whole request is rejected (nothing is written), so
  the Admin UI cannot drift from what the running process uses.
- `GET /api/v1/admin/schema` includes `config_locks` mapping each pinned key
  to its tier.

To edit a locked value, remove the override from `config.yaml` or
`HYDRO_SITE_SETTINGS` and restart the process.

## Core configuration

Core settings (`http`, `database`, `media`, `security`, ...) keep their
existing order: built-in defaults, then `config.yaml`, then environment
variables (`HYDRO_*`), then command-line overrides. Command-line flags are the
final word.
