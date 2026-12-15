# Single-VPS Production Deploy & Automated Restore Drill

A self-contained blueprint for running HydroGo on a single Linux VPS with PostgreSQL (`NOSUPERUSER NOBYPASSRLS`), `systemd`, Caddy TLS, and verified backups/restore drills.

## 1. Create a Restricted PostgreSQL Role

HydroGo uses PostgreSQL Row-Level Security (`FORCE ROW LEVEL SECURITY`) on tenant tables. The application role **must not** be a superuser and **must not** have `BYPASSRLS`:

```sql
CREATE ROLE hydro_app WITH LOGIN PASSWORD 'REPLACE_ME' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE DATABASE hydro_prod OWNER hydro_app;
```

## 2. Directory Layout & Locked Secrets

```bash
sudo useradd --system --home /opt/hydro --shell /usr/sbin/nologin hydro
sudo install -d -o hydro -g hydro -m 0750 /opt/hydro /opt/hydro/bin /opt/hydro/data /opt/hydro/content-types /var/backups/hydro
sudo install -d -o root -g hydro -m 0750 /etc/hydro
# Install the hydro binary and config.yaml
sudo install -o hydro -g hydro -m 0755 ./bin/hydro /opt/hydro/bin/hydro
sudo install -o hydro -g hydro -m 0640 config.example.yaml /opt/hydro/config.yaml
```

Place secrets only in `/etc/hydro/hydro.env` with `chmod 640` (`root:hydro`) or `chmod 600` (owned by `hydro`) — never commit secrets to git:

```dotenv
HYDRO_DATABASE_DIALECT=postgres
HYDRO_DATABASE_DSN=postgres://hydro_app:REPLACE_ME@127.0.0.1:5432/hydro_prod?sslmode=disable
HYDRO_HTTP_ADDRESS=127.0.0.1:8080
HYDRO_PUBLIC_ORIGIN=https://example.com
HYDRO_SECURE_COOKIES=true
HYDRO_ENABLE_HSTS=true
HYDRO_MFA_MASTER_KEY=REPLACE_ME
HYDRO_JWT_SECRET=REPLACE_WITH_32_BYTE_RANDOM_SECRET
RECOVER_SECRET=REPLACE_WITH_SECOND_32_BYTE_RANDOM_SECRET
```

When fronting Caddy with Cloudflare proxy, set `http.trust_cf_connecting_ip: true` (or `HYDRO_HTTP_TRUST_CF_CONNECTING_IP=true`) and restrict origin ports `80/443` in your firewall (`ufw`/`nftables`) to Cloudflare edge CIDRs plus admin SSH.

## 3. Initial Bootstrap & Smoke Check

```bash
set -a; source /etc/hydro/hydro.env; set +a
sudo -u hydro /opt/hydro/bin/hydro migrate --config /opt/hydro/config.yaml
printf '%s\n' 'REPLACE_WITH_ADMIN_PASSWORD' | sudo -u hydro /opt/hydro/bin/hydro create-admin --config /opt/hydro/config.yaml --email admin@example.com --password-stdin
sudo -u hydro /opt/hydro/bin/hydro doctor --config /opt/hydro/config.yaml
```

Install the systemd unit and Caddy config:

```bash
sudo cp deploy/vps/hydro.service /etc/systemd/system/hydro.service
sudo cp deploy/vps/Caddyfile /etc/caddy/Caddyfile
sudo systemctl daemon-reload
sudo systemctl enable --now hydro caddy
```

## 4. Safe Update Sequence (Backup + Migrate + Doctor)

Before upgrading the binary (custom plugin binaries are built with `hydro build --with <module>`):

```bash
sudo HYDRO_BACKUP_DIR=/var/backups/hydro HYDRO_CONFIG=/opt/hydro/config.yaml ./deploy/vps/backup.sh
sudo cp ./hydro.new /opt/hydro/bin/hydro
sudo -u hydro bash -c 'set -a; source /etc/hydro/hydro.env; set +a; /opt/hydro/bin/hydro migrate --config /opt/hydro/config.yaml && /opt/hydro/bin/hydro doctor --config /opt/hydro/config.yaml'
sudo systemctl restart hydro
curl -fsS http://127.0.0.1:8080/readyz
```

## 5. Automated Backup & Restore Drill

Schedule `deploy/vps/backup.sh` via cron or systemd timer and test recovery regularly with `deploy/vps/restore-drill.sh` (verifies checksums and restores the PostgreSQL dump into the configured staging target with restore controls enabled):

```bash
sudo HYDRO_BIN=/opt/hydro/bin/hydro \
     HYDRO_ENV=/etc/hydro/hydro.env \
     HYDRO_CONFIG=/opt/hydro/config.yaml \
     HYDRO_BACKUP_DIR=/var/backups/hydro \
     ./deploy/vps/backup.sh

sudo HYDRO_BIN=/opt/hydro/bin/hydro \
     HYDRO_ENV=/etc/hydro/hydro.env \
     HYDRO_CONFIG=/opt/hydro/config.yaml \
     HYDRO_BACKUP_DIR=/var/backups/hydro \
     ./deploy/vps/restore-drill.sh
```
