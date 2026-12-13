# Customizing the Admin Workspace & App Mode

HydroGo Core provides four composable extensibility layers so vertical applications (ERP, operations portals, client/case management, booking systems) can reuse the embedded Admin SPA without forking Core or building a separate admin frontend.

---

## 1. Visual Themes & Token Overrides (`admin_theme`)

Configure `admin_theme` in `config.yaml`:

```yaml
admin_theme:
  preset: "soft-app" # default | soft-app | minimal-rail
  sidebar_bg: "#f3f5f8"
  page_bg: "#f9fafb"
  card_bg: "#ffffff"
  radius: "16px"
  font_family: "Inter, system-ui, sans-serif"
  force_light: true
  custom_css: "theme/custom.css"
```

- **Presets**:
  - `default` — high-contrast Graphite light/dark surfaces (`0.5rem` radius).
  - `soft-app` — cool ice-grey sidebar, elevated crisp white cards, comfortable workspace padding, `16px` (`1rem`) card corners.
  - `minimal-rail` — clean neutral palette that defaults the desktop sidebar into the compact icon-rail state (`open: false`) until toggled.
- **`force_light: true`** locks out dark mode synchronously in pre-paint (`theme-init.js`) and hides theme switchers in the header and user menu.
- **`custom_css`** serves a local `.css` file (up to 256 KiB) over `GET /admin/custom.css` with `ETag` caching and `X-Content-Type-Options: nosniff`, injected automatically into the Admin SPA `<head>`.

---

## 2. App Mode & Role-Based Navigation (`admin_app`)

Enable `app_mode` to replace default CMS navigation (`Pages`, `News`, `Media`, generic collection lists, and quick-create) with your domain navigation and landing route:

```yaml
admin_app:
  app_mode: true
  default_route: "/schedule"
  hide_quick_create: true
  show_system: false
  sidebar_config:
    show_collections: ["orders"] # optional whitelist of content-type collections
    groups:
      - id: ops
        label: "Operations"
        collapsible: true
        items:
          - id: schedule
            label: "Schedule"
            path: "/schedule"
            icon: "calendar"
            badge_key: "pending_visits"
            permission: "admin.content.read"
            roles: ["admin", "operator"]
  roles:
    admin:
      show_system: true
    operator:
      default_route: "/desk"
```

Available built-in monochromatic SVG icon names: `calendar`, `grid`, `wallet`, `chart`, `users`, `inbox`, `briefcase`, `clock`, `check-circle`, `file-text`, `folder`, `settings`, `bell`, `layers`, `activity`, `tag`, `home`.

---

## 3. Custom Views & Widgets (`admin/extensions` & Go SDK)

### Option A — Pure Go SDK (`RegisterAdminExtension`)

Serve prebuilt ES modules directly from an embedded `fs.FS` in your custom binary without modifying HydroGo Core:

```go
//go:embed ui/dist
var uiFS embed.FS

func Register(app *hydrogo.App) {
	sub, _ := fs.Sub(uiFS, "ui/dist")
	_ = app.RegisterAdminExtension(hydrogo.AdminExtension{
		ID:     "ops-ui",
		Name:   "Operations",
		Assets: sub,
		Routes: []hydrogo.AdminRoute{
			{Path: "/schedule", Title: "Schedule", Entry: "views/schedule.js"},
		},
		NavItems: []hydrogo.AdminNavItem{
			{ID: "schedule", Group: "Operations", Label: "Schedule", Path: "/schedule", Icon: "calendar", BadgeKey: "open_items"},
		},
		Widgets: []hydrogo.AdminWidget{
			{ID: "goal-bar", Slot: "sidebar-bottom", Entry: "widgets/goal.js", Order: 1},
		},
	})
}
```

Each entry JS module is imported dynamically over same-origin `/admin/ext/<id>/<entry>` and must export `mount(el, ctx)`:

```ts
export function mount(el: HTMLElement, ctx: {
  api: unknown;
  router: { navigate(path: string): void };
  auth: { user: unknown; hasPermission(p: string): boolean };
  params: Record<string, string>;
  query: Record<string, string>;
  refreshSidebar(): Promise<void>;
}): (() => void) | void {
  // Mount Svelte/vanilla component and optionally return cleanup function
}
```

### Pinning extension assets (optional SHA-256 / SRI)

A served extension module runs with the admin session, so an operator can pin
the exact bytes of each file. Verification is **off by default** and an
extension without a configured hash keeps loading unchanged:

```yaml
admin_extension_integrity:
  enabled: true
  strict: false          # true also refuses files with no configured hash
  hashes:
    erp-suite/views/schedule.js: "sha256:9f2c...e1"   # or sha256-<base64 SRI>
```

Keys are `<extension id>/<file path>` relative to the extension's asset root,
exactly as they appear after `/admin/ext/`. Get a hash with
`sha256sum <file>` and prefix it with `sha256:`. When a file does not match its
pinned hash the server answers `403` and logs the reason, so a tampered or
stale asset never reaches the browser. Turn `strict` on once every file of an
extension is pinned.

### Option B — Compile-Time Svelte Extensions (`admin/src/extensions/*/index.ts`)

When building a bundled custom distribution, drop an `admin/src/extensions/<name>/index.ts` module exporting an `AdminExtension` object (`id`, `routes`, `navItems`, `widgets`). Vite discovers it automatically via `import.meta.glob`, supporting dynamic `:param` route matching (e.g. `/clients/:id`).

---

## 4. Live Sidebar Counters & Queues API (`AdminSidebarProvider`)

Feed live navigation badge counts and bottom/header KPI queue widgets from Go:

```go
_ = app.AdminSidebarProvider("ops-queues", func(
	ctx context.Context,
	rt *hydrogo.Runtime,
	staff hydrogo.StaffPrincipal,
) (hydrogo.AdminSidebarData, error) {
	goalPct := 78
	return hydrogo.AdminSidebarData{
		Badges: map[string]hydrogo.AdminBadge{
			"open_items": {Count: 23, Tone: "info"},
		},
		Queues: []hydrogo.AdminQueueGroup{
			{
				ID:    "queues",
				Title: "Action Queues",
				Slot:  "sidebar-bottom", // or "header-right"
				Items: []hydrogo.AdminQueueItem{
					{ID: "overdue", Label: "Unpaid Invoices", Count: 6, Href: "/billing", Tone: "warning"},
					{ID: "target", Label: "Monthly Target", ValueText: "78%", Progress: &goalPct, Tone: "success"},
				},
			},
		},
	}, nil
})
```

The Admin SPA fetches `GET /api/v1/admin/sidebar-data` automatically when at least one provider is registered. When the `realtime` module is enabled, publishing any event to channel `"staff:sidebar"` triggers an immediate live refresh in connected staff panels:

```go
_ = rt.Publish(ctx, "staff:sidebar", map[string]any{"reason": "invoice.updated"})
```
