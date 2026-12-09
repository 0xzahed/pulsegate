# PulseGate

**A load balancer that watches its own servers.** PulseGate combines a Layer 7 reverse proxy with uptime monitoring, so traffic moves away from a slow or failing server before users see an error, and you get an alert and an incident record when something breaks.

- **Adaptive balancing**: every backend gets a 0–100 health score from live checks and real traffic. Traffic is shifted by score, not just by "up or down".
- **Uptime monitoring**: HTTP/TCP monitors, incidents, Telegram and email alerts, public status pages.
- **Built-in chaos testing**: kill, slow down or break a demo server from the dashboard and watch the gateway react.
- **Dashboard**: live traffic, health, latency charts, pool and server management over WebSocket.

> **Status:** early development. The backend (gateway, health checker, API) is complete and tested. The dashboard has the Overview and Pools pages; Monitors, Incidents, Chaos, Alerts, Status pages and the public status page are still being built. See [Roadmap](#roadmap).

## Contents

- [How it works](#how-it-works)
- [Quick start](#quick-start)
- [Configuration](#configuration)
- [Balancing algorithms](#balancing-algorithms)
- [Health score](#health-score)
- [Benchmark](#benchmark)
- [API](#api)
- [Project layout](#project-layout)
- [Development](#development)
- [Roadmap](#roadmap)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

## How it works

```
 clients ──> gateway :8080 ──> backend servers
               │  ▲
     events    │  │ health scores (Redis)
               ▼  │
 dashboard <── api :8081 <── pulse (checks, incidents, alerts)
                  │
          PostgreSQL / TimescaleDB
```

| Service | Role |
|---|---|
| `gateway` | Reverse proxy. Picks a backend per request, retries idempotent requests, ejects failing backends, rate limits per IP, exposes Prometheus metrics at `/_pulsegate/metrics`. |
| `pulse` | Runs health checks and monitors on a schedule, computes scores, opens and resolves incidents, sends alerts. |
| `api` | REST + WebSocket control plane (JWT auth) used by the dashboard. |
| `web` (Next.js) | Landing page and dashboard. |
| `postgres` | TimescaleDB for config, check history, metrics and incidents. |
| `redis` | Live health state, pub/sub event bus, chaos flags. |

## Quick start

Requirements: Docker with Compose, and Node.js 20+ with pnpm for the dashboard.

```bash
git clone https://github.com/0xzahed/pulsegate.git
cd pulsegate

cp .env.example .env
# edit .env: set JWT_SECRET (openssl rand -hex 32) and ADMIN_PASSWORD

docker compose up -d        # backend, demo servers, database

cd web
pnpm install
pnpm dev                    # http://localhost:3000
```

| URL | What |
|---|---|
| http://localhost:3000 | Landing page and dashboard |
| http://localhost:8080 | Gateway (try `/api/hello`) |
| http://localhost:8081/api/v1 | Control API |

Sign in with `ADMIN_EMAIL` / `ADMIN_PASSWORD` from your `.env`. The first start seeds two demo pools (`api` and `web`), a TCP monitor and a status page called `demo`.

To see traffic on the dashboard, generate some load:

```bash
docker run --rm --user "$(id -u):$(id -g)" --network pulsegate_default \
  -v "$PWD/loadtest:/scripts" grafana/k6 run -e VUS=30 -e DURATION=5m /scripts/baseline.js
```

## Configuration

Secrets and alert delivery come from environment variables (`.env`):

| Variable | Purpose |
|---|---|
| `POSTGRES_PASSWORD` | Database password |
| `JWT_SECRET` | Signs login tokens. At least 32 random characters |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` | Admin account created on first start |
| `TELEGRAM_BOT_TOKEN` | Optional, enables Telegram alerts |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` | Optional, enables email alerts |
| `NEXT_PUBLIC_API_URL` (web) | API address for the dashboard. Defaults to `http://localhost:8081` |

Gateway and health tuning live in [`config/pulsegate.yaml`](config/pulsegate.yaml) (check interval, thresholds, slow start, rate limit, retries). The `seed` section is only read on the first start; after that, manage pools and servers from the dashboard.

## Balancing algorithms

| Algorithm | Behaviour |
|---|---|
| `round_robin` | Equal turns. |
| `least_connections` | Fewest in-flight requests. |
| `weighted` | Smooth weighted round robin (nginx style). |
| `adaptive` | Health-weighted least connections: in-flight requests divided by effective weight, where effective weight is `weight × score/100 × slow-start factor`. Ties are broken by smooth weighted round robin. |

## Health score

Each backend is scored from 0 to 100:

```
score = 100 × availability × (1 − error rate) × min(1, target latency / p95 latency)
```

The score is smoothed with an EWMA (α = 0.3) and maps to a state: `healthy`, `degraded`, `down`, `recovering`, `unknown`.

- A server is marked **down** only after 3 consecutive failed checks, so one blip does not trigger an alert.
- A down server needs 3 passing checks to become **recovering**, then ramps traffic back up over a 60 s slow start.
- A 5 point hysteresis stops a server flapping between `degraded` and `healthy`.
- If every backend looks down, the gateway enters panic mode and routes to all of them rather than returning errors for everything.

## Benchmark

One of three servers made slow (+800 ms per request), 100 virtual users, 30 s, run with [k6](https://k6.io) through `scripts/compare.sh`:

| Algorithm | Requests/s | p95 | p99 | Failed |
|---|---|---|---|---|
| Round robin | 342 | 829 ms | 831 ms | 0 |
| Least connections | 3,493 | 29.6 ms | 818 ms | 0 |
| **Adaptive** | **4,953** | **28.2 ms** | **30.7 ms** | **0** |

Killing a server mid-test (106,741 requests) produced 0 failed requests; an incident opened automatically and resolved after recovery. These numbers come from a single machine with local demo servers, so treat them as relative, not absolute.

Reproduce with:

```bash
scripts/compare.sh slow 30s 100     # modes: slow | error | kill | none
```

## API

Base path `/api/v1`. All routes except login, the public status page and `/ws` need `Authorization: Bearer <token>`.

```bash
TOKEN=$(curl -s localhost:8081/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@pulsegate.local","password":"..."}' | jq -r .token)

curl -H "Authorization: Bearer $TOKEN" localhost:8081/api/v1/pools
```

Resources: `pools`, `backends`, `monitors`, `incidents`, `alert-channels`, `chaos`, `status-pages`, plus `overview`, `live`, `activity`, `gateway/metrics`, and `GET /public/status/{slug}`. See `backend/internal/api/server.go` for the full route list.

## Project layout

```
backend/            Go module (gateway, pulse, api, demo servers)
  cmd/              entry points
  internal/         balancer, health, proxy, checker, alert, pulse, api, store
config/             gateway and seed configuration
web/                Next.js dashboard and landing page
loadtest/           k6 scripts
scripts/            compare.sh (benchmark), redeploy.sh (rebuild and restart)
docker-compose.yml  full stack
```

## Development

Backend (Go 1.26):

```bash
cd backend
go vet ./...
go test -race ./...
```

Frontend:

```bash
cd web
pnpm install
pnpm dev
pnpm lint
```

After changing backend code, rebuild and restart the containers with `scripts/redeploy.sh`.

Notes:
- Docker installed from snap can fail with "permission denied" on `docker stop` / `docker kill`. `scripts/redeploy.sh` works around this.
- The Next.js app uses `cacheComponents`. Check `web/AGENTS.md` and the bundled docs in `web/node_modules/next/dist/docs` before changing routing or data fetching.

## Roadmap

- [x] Gateway with four algorithms, retries, ejection, rate limiting, Prometheus metrics
- [x] Health scoring, incidents, Telegram and email alerts
- [x] Control API and WebSocket events
- [x] Landing page, login, dashboard Overview and Pools
- [ ] Dashboard: server detail, Monitors, Incidents, Chaos, Alerts, Status pages
- [ ] Public status page (`/status/[slug]`)
- [ ] Dashboard Dockerfile and compose service
- [ ] Screenshots in this README
- [ ] CI (Go tests, lint, build)

## Contributing

Issues and pull requests are welcome.

1. Open an issue first for larger changes so we can agree on the approach.
2. Fork, create a branch, and keep each pull request focused on one change.
3. Add or update tests for behaviour changes. `go test -race ./...` and `pnpm lint` must pass.
4. Describe what changed and why in the pull request.

## Security

Do not open a public issue for a vulnerability. Report it privately through GitHub's "Report a vulnerability" option on the repository's Security tab. Before deploying anywhere public, change `JWT_SECRET`, `ADMIN_PASSWORD` and `POSTGRES_PASSWORD`, and do not expose the chaos endpoints or demo servers.

## License

No license has been chosen yet. Until one is added, all rights are reserved. [MIT](https://choosealicense.com/licenses/mit/) is a common choice for projects like this.
