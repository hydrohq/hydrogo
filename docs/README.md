# Documentation

Complete index of Markdown documents under `docs/`.

## Guides & reference

| Document | Contents |
|---|---|
| [VISION.md](VISION.md) | HydroGo Architecture & Roadmap (HydroGo 2.0) |
| [getting-started.md](getting-started.md) | Getting started |
| [content-types.md](content-types.md) | Content types |
| [commerce.md](commerce.md) | Commerce |
| [multi-tenancy.md](multi-tenancy.md) | Multi-tenancy |
| [admin-customization.md](admin-customization.md) | Customizing the Admin Workspace & App Mode |
| [deployment.md](deployment.md) | Deployment |
| [upgrading.md](upgrading.md) | Upgrading and versions |
| [telemetry.md](telemetry.md) | Telemetry |
| [HEADLESS_API.md](HEADLESS_API.md) | HydroGo v2 Headless API Guide |
| [DEVELOPMENT.md](DEVELOPMENT.md) | Development |
| [SECURITY.md](SECURITY.md) | Security Policy |
| [PROJECT_CONTEXT.md](PROJECT_CONTEXT.md) | HydroGo Project Context |
| [DOCS.md](DOCS.md) | HydroGo Documentation |

## API contracts

| Document | Contents |
|---|---|
| [api/MOBILE_API_SPECIFICATION.md](api/MOBILE_API_SPECIFICATION.md) | Staff Mobile API Specification & Integration Guide |

## Architecture

| Document | Contents |
|---|---|
| [architecture/CODEMAP.md](architecture/CODEMAP.md) | Code map |
| [architecture/DIAGRAMS.md](architecture/DIAGRAMS.md) | Architecture diagrams (Mermaid) |
| [architecture/CONFIG_PRECEDENCE.md](architecture/CONFIG_PRECEDENCE.md) | Configuration and settings precedence |
| [architecture/MASTER_BRIEF.md](architecture/MASTER_BRIEF.md) | HydroGo Core Master Architecture Brief & Delivery Charter |

## Decision records

| Document | Contents |
|---|---|
| [decisions/0001-cms-focus.md](decisions/0001-cms-focus.md) | 0001: Refocus HydroGo as a CMS |
| [decisions/0002-content-types.md](decisions/0002-content-types.md) | 0002: One way to define a content type |
| [decisions/0003-social-sign-in.md](decisions/0003-social-sign-in.md) | 0003: Social sign-in for both admin staff and members |
| [decisions/0004-theme-appearance-css.md](decisions/0004-theme-appearance-css.md) | 0004: Theme contract carries the admin's Appearance CSS |
| [decisions/0005-admin-svelte-spa.md](decisions/0005-admin-svelte-spa.md) | 0005: Headless core, admin panel rebuilt as a Svelte SPA |
| [decisions/0006-freeze-legacy-peripherals-and-view-pipeline.md](decisions/0006-freeze-legacy-peripherals-and-view-pipeline.md) | 0006: Freeze legacy peripherals and native view pipeline |
| [decisions/0007-template-cms-distribution.md](decisions/0007-template-cms-distribution.md) | 0007: Distribute HydroGo as a template CMS |
| [decisions/0008-business-application-capabilities.md](decisions/0008-business-application-capabilities.md) | 0008: Business-application capabilities in core |
| [decisions/0009-core-owned-event-outbox-and-migration-baseline.md](decisions/0009-core-owned-event-outbox-and-migration-baseline.md) | 0009: Core-owned event outbox and a migration baseline for new databases |
| [decisions/0010-generic-reports-and-jobs.md](decisions/0010-generic-reports-and-jobs.md) | 0010: Generic reports and job visibility in core, not per project |
| [decisions/0011-generated-role-permission-tests.md](decisions/0011-generated-role-permission-tests.md) | 0011: Generate per-role permission tests from content types |
| [decisions/0012-commerce-catalog-as-content-types.md](decisions/0012-commerce-catalog-as-content-types.md) | 0012: Commerce catalog as content types, not a new engine feature |
| [decisions/0013-commerce-cart-checkout-module.md](decisions/0013-commerce-cart-checkout-module.md) | 0013: `modules/commerce` for stock, cart, checkout and orders |
| [decisions/0015-commerce-starter.md](decisions/0015-commerce-starter.md) | 0015: `examples/commerce-starter` |
| [decisions/0016-commerce-starter-catalog-sections.md](decisions/0016-commerce-starter-catalog-sections.md) | 0016: Commerce starter catalog sections (category pages, search, galleries) |
| [decisions/0017-commerce-tax-shipping-discounts-currencies.md](decisions/0017-commerce-tax-shipping-discounts-currencies.md) | 0017: Tax, shipping, discount codes and display currencies |
| [decisions/0018-commerce-reconciliation.md](decisions/0018-commerce-reconciliation.md) | 0018: Commerce reconciliation and drift alerting |
| [decisions/0019-commerce-order-notifications-and-member-login.md](decisions/0019-commerce-order-notifications-and-member-login.md) | 0019: Order notifications and storefront member login |
| [decisions/0021-commerce-admin-orders-and-payment-scope.md](decisions/0021-commerce-admin-orders-and-payment-scope.md) | 0021: Admin order screen, order district, and parking payment/carrier verification |
| [decisions/0022-audit-remediation.md](decisions/0022-audit-remediation.md) | 0022: 2026-10-24 audit remediation |
| [decisions/0023-frontend-toolchain-bump-and-sveltekit-3-blocker.md](decisions/0023-frontend-toolchain-bump-and-sveltekit-3-blocker.md) | 0023: Admin toolchain bump; SvelteKit 3 blocked by an env-folding regression |
| [decisions/0024-news-taxonomy-tenant-isolation.md](decisions/0024-news-taxonomy-tenant-isolation.md) | 0024: News taxonomy had no tenant isolation at all |
| [decisions/0025-sveltekit-cve-mitigation-without-the-major-bump.md](decisions/0025-sveltekit-cve-mitigation-without-the-major-bump.md) | 0025: Closing the two SvelteKit CVEs without the blocked version bump |
| [decisions/0026-sveltekit-starter-static-adapter.md](decisions/0026-sveltekit-starter-static-adapter.md) | 0026: `sveltekit-starter` converted to a static SPA (adapter-static) |
| [decisions/0027-realtime-baas-and-row-level-access-rules.md](decisions/0027-realtime-baas-and-row-level-access-rules.md) | 0027: Realtime BaaS (PocketBase Parity) and Row-Level Access Rules |
| [decisions/0028-ai-agent-control-plane-and-mcp.md](decisions/0028-ai-agent-control-plane-and-mcp.md) | 0028: AI-Agent Control Plane & Model Context Protocol (MCP) Architecture |
| [decisions/0029-platform-orchestrator-and-resource-governor.md](decisions/0029-platform-orchestrator-and-resource-governor.md) | 0029: Platform Orchestrator, Resource Governor & Multi-Tenant SaaS Control Plane |
| [decisions/0030-ai-workspace-copilot-and-boutique-factory.md](decisions/0030-ai-workspace-copilot-and-boutique-factory.md) | 0030. Multi-Adapter AI Workspace Copilot and Digital Boutique Factory |
| [decisions/0031-ai-generation-and-prompt-registry.md](decisions/0031-ai-generation-and-prompt-registry.md) | 0031. AI Generation Engine, Prompt Registry, and Section-Based Storefront |
| [decisions/0032-fail-closed-rls-and-zero-dependency-memory-engine.md](decisions/0032-fail-closed-rls-and-zero-dependency-memory-engine.md) | 0032. Fail-Closed PostgreSQL RLS, Zero-Dependency In-Memory Engine, and Storefront Resilience |
| [decisions/0035-framework-like-application-engine-vision.md](decisions/0035-framework-like-application-engine-vision.md) | 0035: Realigning HydroGo as a Framework-like Go CMS & Application Engine |
| [decisions/0036-config-extensions-for-add-on-modules.md](decisions/0036-config-extensions-for-add-on-modules.md) | 0036: Config extensions for add-on modules |
| [decisions/0037-first-run-locale-and-translated-labels.md](decisions/0037-first-run-locale-and-translated-labels.md) | 0037: English first run and translated content type labels |
| [decisions/0038-telemetry-opt-out.md](decisions/0038-telemetry-opt-out.md) | 0038. Installation telemetry is on by default and opt-out |
| [decisions/0039-go-extensibility-api.md](decisions/0039-go-extensibility-api.md) | ADR 0039: Public Go Extensibility API (`github.com/hydrohq/hydrogo`) |
| [decisions/0040-durable-workflows.md](decisions/0040-durable-workflows.md) | ADR 0040: Declarative Durable Workflows |
| [decisions/0041-admin-extension-integrity.md](decisions/0041-admin-extension-integrity.md) | 0041: Optional SHA-256 pinning for Admin extension assets |
| [decisions/0042-telemetry-usage-and-environment.md](decisions/0042-telemetry-usage-and-environment.md) | 0042: Telemetry environment tagging, built-in module usage, and anti-noise rules |
| [decisions/README.md](decisions/README.md) | Decision records |

## Other

| Document | Contents |
|---|---|
| [README.md](README.md) | Documentation |
| [guides/mcp-agent-guide.md](guides/mcp-agent-guide.md) | HydroGo AI Agent Guide (Model Context Protocol) |

Machine-readable OpenAPI contracts live in [`api/`](api/) (`public-content-v1.openapi.json`, `mobile-v1.openapi.json`, `member-mobile-v1.openapi.json`) with baselines in [`api/baselines/`](api/baselines/).
