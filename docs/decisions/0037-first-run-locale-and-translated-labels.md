# 0037: English first run and translated content type labels

- Status: Accepted
- Date: 2026-12-05

## Context

`config.Load` defaults `i18n.default_locale` to `tr`. A new user running `hydro serve` in an empty folder, or `hydro new`, got `"locale":"tr"` in every API response although the project is documented in English. Live deployments (BEYOND, kiziroglu) have no `i18n:` block and rely on that default, and they take patch updates automatically, so changing it in `config.Load` would hide their stored `tr` content.

The admin UI follows the browser language, while content type labels are one string. A Turkish browser therefore showed "Sayfalar" next to "FAQ" and "Question girin...".

## Decision

1. `config.Load` keeps `tr` as its default. Zero-config `hydro serve` sets `en` (unless `HYDRO_DEFAULT_LOCALE` / `HYDRO_LOCALES` is set), and `hydro new` writes an explicit `i18n:` block: `tr` for `tr-*` presets, `en` for the rest.
2. Content types and their fields accept an optional `labels:` map keyed by admin locale (`labels: {tr: "SSS"}`). The admin schema carries it; the admin schema store swaps in the label for the active admin language. `label` stays required and is the fallback.
3. `/api/v1/openapi.json` and `hydro sdk generate` include the embedded Pages and News spec (`docs/api`), with the paths of inactive modules removed.

## Consequences

- Zero-config folders created with 0.7.5 or 0.7.6 store content under `tr`; set `HYDRO_DEFAULT_LOCALE=tr` to keep reading it.
- Stock first-run types (site settings, navigation, comments, galleries, FAQ) ship Turkish labels; other stock types can add them the same way.
