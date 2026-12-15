# Commerce Starter Blueprint

Runnable storefront & back-office blueprint demonstrating:

- `core`, `auth`, `media`, `collections`, and `commerce` modules wired together
- Catalog, cart, checkout, tax (`inclusive: true`), shipping threshold, and display currency conversion
- Atomic inventory adjustments (`+N` / `-N` stock delta APIs + Stock ledger in Admin Studio)
- Catalog content types (`categories`, `products`, `variants`, `product_images`) and a declarative `campaigns` collection alongside built-in commerce tables

## Quickstart

```bash
hydro migrate --config config.yaml
printf '%s\n' "$ADMIN_PASSWORD" | hydro create-admin --config config.yaml --email admin@example.com --password-stdin
hydro serve --config config.yaml --dev
```

Open `http://127.0.0.1:8080/admin` for Admin Studio, and inspect:

- Public catalog endpoints under `/api/v1/commerce/`
- Atomic stock delta endpoints under `/api/v1/admin/commerce/stock/`
- Declarative content endpoints at `/api/v1/content/campaigns`
