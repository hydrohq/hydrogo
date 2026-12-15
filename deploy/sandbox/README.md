# Public Interactive Sandbox (`demo.hydrogo.dev`)

Auto-resetting evaluation deployment blueprint for Admin Studio, declarative YAML schemas (`projects.yaml` Kanban/Tabs/SSE/Revisions), and safe live API exploration.

## Guardrails Built Into Sandbox Mode

- `sandbox.enabled: true` + `sandbox.block_destructive: true`: stamps `X-Hydro-Sandbox: active` and rejects mutating admin calls to `/api/v1/admin/system*`, `/api/v1/admin/backups*`, `/api/v1/admin/security/ip-bans*`, `/api/v1/admin/auth/oauth*`, `/api/v1/admin/account/password`, and `DELETE` on users/roles (`403 Forbidden`).
- `security.egress.mode: airgapped`: blocks all outbound HTTP requests from webhooks, workflows, or AI providers so the public sandbox cannot act as an SSRF/relay host.
- Every 15 minutes (`hydro-sandbox-reset.timer`), `reset-sandbox.sh` rebuilds a fresh SQLite snapshot in an isolated temp directory, seeds sample content (`hydro seed --confirm-demo --clean`), recreates the evaluator admin (`HYDRO_DEMO_EMAIL` / `HYDRO_DEMO_PASSWORD` from `/etc/hydro-sandbox/sandbox.env`), and swaps the DB cleanly.

## Setup

```bash
sudo useradd --system --home /opt/hydro-sandbox --shell /usr/sbin/nologin hydro-sandbox
sudo install -d -o hydro-sandbox -g hydro-sandbox -m 0750 /opt/hydro-sandbox /opt/hydro-sandbox/bin /opt/hydro-sandbox/data /opt/hydro-sandbox/content-types
sudo install -d -o root -g hydro-sandbox -m 0750 /etc/hydro-sandbox
# Install the hydro binary (build from a checkout or copy the release binary)
sudo install -o hydro-sandbox -g hydro-sandbox -m 0755 ./bin/hydro /opt/hydro-sandbox/bin/hydro
```

Create `/etc/hydro-sandbox/sandbox.env` (`chmod 640`, owned by `root:hydro-sandbox`):

```dotenv
HYDRO_SANDBOX_ENABLED=true
HYDRO_DEMO_EMAIL=demo@hydrogo.dev
HYDRO_DEMO_PASSWORD=REPLACE_ME
```

Install files, run the first reset, and enable the timer:

```bash
sudo cp deploy/sandbox/config.yaml /opt/hydro-sandbox/config.yaml
sudo cp deploy/sandbox/content-types/projects.yaml /opt/hydro-sandbox/content-types/projects.yaml
sudo cp deploy/sandbox/reset-sandbox.sh /opt/hydro-sandbox/reset-sandbox.sh
sudo chmod 0750 /opt/hydro-sandbox/reset-sandbox.sh
sudo cp deploy/sandbox/hydro-sandbox.service /etc/systemd/system/
sudo cp deploy/sandbox/hydro-sandbox-reset.service /etc/systemd/system/
sudo cp deploy/sandbox/hydro-sandbox-reset.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo /opt/hydro-sandbox/reset-sandbox.sh
sudo systemctl enable --now hydro-sandbox.service hydro-sandbox-reset.timer
```
