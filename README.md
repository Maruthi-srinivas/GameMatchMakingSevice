# Game Matchmaking Service (V10)

Docker-first 5v5 matchmaking backend. The host only needs **Docker Desktop** (or Docker Engine + Compose). Do not install Go, Node, Redis, or PostgreSQL locally.

V10 adds **Kubernetes manifests**, **k6 load tests**, and **GitHub Actions**. V9 added **Prometheus + Grafana + Jaeger** (`/metrics`, `/readyz`, traces). V8 is the outbox/stream path. V7 is the sim + lifecycle. Multiple workers, `CLAIMED` leases, and optional `Idempotency-Key` from V6 remain.

## Quick start

```bash
cp .env.example .env   # optional; compose has the same defaults
docker compose up --build
```

Wait until `api` is healthy, then the API is at `http://localhost:8080` and the lobby UI is at `http://localhost:3000`. Grafana is at `http://localhost:3001` (admin/admin). Jaeger is at `http://localhost:16686`. Prometheus is at `http://localhost:9091`.

### Useful commands

```bash
docker compose up --build
docker compose up --build --scale worker=2
docker compose up -d
docker compose ps
docker compose logs -f api
docker compose logs -f worker
docker compose logs -f allocator
docker compose logs -f frontend
docker compose exec redis redis-cli
docker compose exec postgres psql -U matchmaking -d matchmaking
docker compose run --rm migrations
docker compose --profile load run --rm load-seed
docker compose --profile load run --rm k6
docker compose down
docker compose down -v   # destroys the postgres volume; use carefully
```

If you have `make`: `make up`, `make up-workers` (two workers), `make down`, `make logs-api`, `make logs-allocator`, `make test`, `make load`.

### Scale workers (V6)

The worker service has no fixed `container_name`, so Compose can start replicas. Each replica uses `WORKER_ID` or the container hostname and holds a short claim lease (`CLAIM_LEASE_MS`, default 5000).

```bash
docker compose up --build --scale worker=2
```

Two workers cannot persist the same 10 players: Lua claims all 10 as `CLAIMED` or none. The loser retries next tick. `MATCH_FOUND` is published only after Postgres insert and a Lua commit to `MATCHED`.

**Kill-worker demo:** queue 10 players, then kill one worker while it is claiming. Those players return to `QUEUED` when the lease expires (default 5s) and the surviving worker matches them.

```bash
docker compose ps
docker kill <worker-container-id>
```

## Lobby UI

A React lobby is built inside Docker (Vite) and served by nginx on port 3000. nginx proxies the APIs and WebSocket (no CORS, no host Node/npm).

```bash
docker compose up --build
```

Open [http://localhost:3000](http://localhost:3000). Then:

1. Pick an agent on the roster. `QUEUED` / `CLAIMED` / `MATCHED` cards are locked; hover them to see why.
2. Invite same-region idle agents into your party (max 5). They stay on your team when a match forms.
3. Click **Find Match**. The client silently fills remaining seats in your region with similar rating and ping so a 5v5 can form. Cancel dequeues you, your party, and those fillers.
4. Wait for **MATCH FOUND**, then a simulated server assignment (`SERVER_READY`). Click **Ready**. Fillers and party members the client queued auto-accept. Miss the deadline and the match cancels; everyone is requeued.
5. After a short **IN GAME** window the sim completes, ratings move ±25, and you can **Return to lobby** (releases **you** to `IDLE`). The other nine stay occupied until they return or Redis is cleared. Use **Switch** in the lobby header to go back to agent select. To unlock everyone at once:

```bash
docker compose restart redis
```

6. EU agents (`player16`–`player25`) only match with EU. NA and EU never share a match.

Rebuild only the UI after frontend changes: `docker compose up --build frontend`.

## Seed players

Migrations insert 25 demo players (15 NA, 10 EU). The lobby shows game-style agent names; APIs still use these usernames and UUIDs as `player_id`:

| Username | UUID | Rating | Region | Ping |
|---|---|---|---|---|
| player01 | `00000000-0000-4000-8000-000000000001` | 800 | na | 25ms |
| player02 | `00000000-0000-4000-8000-000000000002` | 860 | na | 27ms |
| player03 | `00000000-0000-4000-8000-000000000003` | 920 | na | 29ms |
| player04 | `00000000-0000-4000-8000-000000000004` | 980 | na | 31ms |
| player05 | `00000000-0000-4000-8000-000000000005` | 1040 | na | 33ms |
| player06 | `00000000-0000-4000-8000-000000000006` | 1100 | na | 35ms |
| player07 | `00000000-0000-4000-8000-000000000007` | 1160 | na | 37ms |
| player08 | `00000000-0000-4000-8000-000000000008` | 1220 | na | 39ms |
| player09 | `00000000-0000-4000-8000-000000000009` | 1280 | na | 41ms |
| player10 | `00000000-0000-4000-8000-000000000010` | 1340 | na | 43ms |
| player11 | `00000000-0000-4000-8000-000000000011` | 800 | na | 150ms |
| player12 | `00000000-0000-4000-8000-000000000012` | 860 | na | 157ms |
| player13 | `00000000-0000-4000-8000-000000000013` | 920 | na | 164ms |
| player14 | `00000000-0000-4000-8000-000000000014` | 980 | na | 171ms |
| player15 | `00000000-0000-4000-8000-000000000015` | 1040 | na | 178ms |
| player16 | `00000000-0000-4000-8000-000000000016` | 800 | eu | 30ms |
| player17 | `00000000-0000-4000-8000-000000000017` | 860 | eu | 35ms |
| player18 | `00000000-0000-4000-8000-000000000018` | 920 | eu | 40ms |
| player19 | `00000000-0000-4000-8000-000000000019` | 980 | eu | 45ms |
| player20 | `00000000-0000-4000-8000-000000000020` | 1040 | eu | 50ms |
| player21 | `00000000-0000-4000-8000-000000000021` | 860 | eu | 33ms |
| player22 | `00000000-0000-4000-8000-000000000022` | 920 | eu | 37ms |
| player23 | `00000000-0000-4000-8000-000000000023` | 980 | eu | 41ms |
| player24 | `00000000-0000-4000-8000-000000000024` | 1040 | eu | 46ms |
| player25 | `00000000-0000-4000-8000-000000000025` | 1100 | eu | 52ms |

The worker watches `QUEUES=ranked_5v5:na,ranked_5v5:eu`. Ping comes from `players.latency_ms` (not the join body). NA and EU never mix.

## API

Full request/response examples: [docs/api.md](docs/api.md).

| Method | Path | Notes |
|---|---|---|
| `GET` | `/healthz` | Liveness (no Redis/Postgres check) |
| `GET` | `/readyz` | Readiness: pings Redis + Postgres; 503 if either is down |
| `GET` | `/metrics` | Prometheus metrics |
| `POST` | `/matchmaking/join` | Body: `player_id`, `game_mode`, `region`. Optional header `Idempotency-Key`. Leader join queues the whole party |
| `POST` | `/matchmaking/leave` | Body: `player_id`. Optional header `Idempotency-Key`. Leader leave dequeues the party |
| `POST` | `/matchmaking/return` | Body: `player_id`. `MATCHED` → `IDLE` for this player only. `CLAIMED` conflicts |
| `GET` | `/matchmaking/status?player_id=` | Redis occupancy plus `match_status` / server when `match_id` is set |
| `GET` | `/ws/matchmaking?player_id=` | WebSocket: `QUEUE_JOINED`, `QUEUE_UPDATED`, `MATCH_FOUND`, `SERVER_READY`, `MATCH_CANCELLED`, `REQUEUED`, `MATCH_COMPLETED` |
| `GET` | `/players/{playerId}` | Seed player profile (includes `latency_ms`) |
| `GET` | `/matches/{matchId}` | Teams, quality, ping, server assignment, accept flags, rating changes |
| `POST` | `/matches/{matchId}/accept` | Body: `player_id`. Only while match is `READY` |
| `POST` | `/matches/{matchId}/cancel` | Body: `player_id`. Cancels the match and requeues all 10 |
| `POST` | `/matches/{matchId}/complete` | Optional `{winner_team}`. Writes result + MMR |
| `POST` | `/parties` | Body: `leader_id` |
| `GET` | `/parties/{partyId}` | Party + members |
| `POST` | `/parties/{partyId}/members` | Body: `player_id` |
| `DELETE` | `/parties/{partyId}/members/{playerId}` | Query: `actor_id` |
| `POST` | `/parties/{partyId}/disband` | Body: `leader_id` |

State machine: Redis occupancy `IDLE → QUEUED → CLAIMED → MATCHED` (join/leave 409 while `CLAIMED`/`MATCHED`). Postgres match status `MATCHED → SERVER_ALLOCATING → READY → IN_GAME → COMPLETED` (or `CANCELLED`). Leave: `QUEUED → IDLE`. `POST /matchmaking/return` releases **this player** from Redis `MATCHED` without cancelling the match. Allocation happens **after** Lua commit, not during `CLAIMED`.

Match lifecycle events are written to a Postgres **outbox** in the same transaction as the match write, then relayed to Redis Stream `matchmaking:events`. API replicas `XREAD` the stream (not a consumer group). Queue join/update events `XADD` directly. There is no Kafka.

**Allocation-fail demo:** `ALLOC_FAIL_RATE=1 docker compose up --build`. Matches cancel and the ten players return to `QUEUED`.

**Accept-timeout demo:** form a match via curl (no Ready). After `ACCEPT_TIMEOUT_MS` (default 15s) the match is `CANCELLED` and players are requeued.

Optional `Idempotency-Key` on JOIN and LEAVE (TTL ~10 minutes): the same key plus the same player/mode/region replays the stored JSON without a second queue mutation. The same key with a different player or operation returns 409. An empty header keeps the existing Lua `IDEMPOTENT` behavior for a repeat join of the same mode/region.

## Verify V1 (10-player match)

From bash or Git Bash (use `curl.exe` on Windows PowerShell if `curl` is aliased):

```bash
# Health and a seed player
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/players/00000000-0000-4000-8000-000000000001

# Join 10 players
for i in $(seq -w 1 10); do
  curl -s -X POST http://localhost:8080/matchmaking/join \
    -H "Content-Type: application/json" \
    -d "{\"player_id\":\"00000000-0000-4000-8000-0000000000${i}\",\"game_mode\":\"ranked_5v5\",\"region\":\"na\"}"
  echo
done

# Poll status — Redis occupancy MATCHED, match_status READY after allocate
curl -s "http://localhost:8080/matchmaking/status?player_id=00000000-0000-4000-8000-000000000001"

# Copy match_id from the previous response
curl -s http://localhost:8080/matches/<match_id>

# Ready-check all 10 so the sim can start (skip this to demo accept timeout)
for i in $(seq -w 1 10); do
  curl -s -X POST http://localhost:8080/matches/<match_id>/accept \
    -H "Content-Type: application/json" \
    -d "{\"player_id\":\"00000000-0000-4000-8000-0000000000${i}\"}"
  echo
done
# After MATCH_DURATION_MS (~8s): GET match → COMPLETED + rating_changes
# Redis XRANGE matchmaking:events - + COUNT 20  → MATCH_FOUND then SERVER_READY

# 11th player stays QUEUED
curl -s -X POST http://localhost:8080/matchmaking/join \
  -H "Content-Type: application/json" \
  -d '{"player_id":"00000000-0000-4000-8000-000000000011","game_mode":"ranked_5v5","region":"na"}'
curl -s "http://localhost:8080/matchmaking/status?player_id=00000000-0000-4000-8000-000000000011"

# Leave the queued player
curl -s -X POST http://localhost:8080/matchmaking/leave \
  -H "Content-Type: application/json" \
  -d '{"player_id":"00000000-0000-4000-8000-000000000011"}'

# Duplicate join of a MATCHED player returns 409
curl -s -o /dev/null -w "%{http_code}" -X POST http://localhost:8080/matchmaking/join \
  -H "Content-Type: application/json" \
  -d '{"player_id":"00000000-0000-4000-8000-000000000001","game_mode":"ranked_5v5","region":"na"}'
```

PowerShell (write JSON to a file; `curl.exe -d "..."` quoting often produces an empty body):

```powershell
New-Item -ItemType Directory -Force -Path tmp | Out-Null
1..10 | ForEach-Object {
  $id = "00000000-0000-4000-8000-{0:D12}" -f $_
  $json = "{`"player_id`":`"$id`",`"game_mode`":`"ranked_5v5`",`"region`":`"na`"}"
  [System.IO.File]::WriteAllText("$pwd\tmp\join.json", $json)
  curl.exe -s -X POST http://localhost:8080/matchmaking/join `
    -H "Content-Type: application/json" `
    --data-binary "@tmp/join.json"
  Write-Output ""
}

curl.exe -s "http://localhost:8080/matchmaking/status?player_id=00000000-0000-4000-8000-000000000001"
```

Restarting the API keeps `MATCHED` visible as long as Redis was not wiped. **Restarting Redis drops queues and hot player state by design.** Postgres match rows still survive. `docker compose down -v` also deletes the database.

## Observability (V9)

Compose starts Prometheus, Grafana, and Jaeger with the stack.

| UI | URL | Login |
|---|---|---|
| Grafana | http://localhost:3001 | `admin` / `admin` (anonymous viewer also works) |
| Jaeger | http://localhost:16686 | none |
| Prometheus | http://localhost:9091 | none |

The **Matchmaking** dashboard shows queue depth by region, matches/sec, claim/allocation failures, CLAIMED leases, wait time, HTTP p95, WebSocket count, and scrape `up`.

**See a match form:** queue 10 NA players (lobby or curl). Queue depth drops and matches/sec ticks up. In Jaeger, search service `worker` for `matchmaking.processQueue` (claim → persist → commit → allocate).

**Worker-down alert:** with two workers (`docker compose up --build --scale worker=2`), kill one:

```bash
docker compose ps
docker kill <worker-container-id>
```

Grafana → Alerting should fire **Worker down** within about a minute (`up{job="worker"}` missing). Leased `CLAIMED` players return to `QUEUED` when the 5s lease expires.

**Allocation-fail alert:** `ALLOC_FAIL_RATE=1 docker compose up --build` raises **Allocation failure rate**.

`GET /healthz` stays liveness (Compose healthchecks). `GET /readyz` returns 503 if Redis or Postgres is down. Worker metrics live on `:9090` (not published to the host; Prometheus scrapes via Docker service discovery so `--scale worker=2` still works).

## Kubernetes (V10)

Compose remains the daily path. Manifests in `deploy/k8s` are kind-ready. Region-sharded workers: `worker-na` (`QUEUES=ranked_5v5:na`, 2 replicas) and `worker-eu` (`QUEUES=ranked_5v5:eu`). Lua still claims all 10 or none, so two NA workers cannot double-match the same players.

```bash
docker compose build
kind create cluster --config deploy/k8s/kind.yaml
kind load docker-image bematch-backend:local
kind load docker-image bematch-frontend:local
kind load docker-image bematch-migrations:local
kubectl apply -k deploy/k8s
kubectl -n matchmaking wait --for=condition=complete job/migrations --timeout=120s
kubectl -n matchmaking rollout status deploy/api
```

Kind extra port maps: API `8080`, lobby `3000`, Grafana `3001`, Jaeger `16686`. Probes: liveness `/healthz`, readiness `/readyz`.

## Load test (V10)

Join requires a `players` row. The load profile seeds 1000 NA + 200 EU synthetic IDs (`load01`… not shown in the lobby roster) then runs k6 100 → 1000 VUs.

```bash
docker compose up --build -d
make load
```

The simulated fleet is **20 servers**. Matches/sec will plateau when the allocator is saturated; that is the capacity number, not a k6 bug.

Thresholds: p95 join HTTP < 500ms, error rate < 5%. Each VU joins, waits 2s, then leaves or returns so occupancy does not jam.

## Failure injection

| Action | What to watch |
|---|---|
| `docker kill` a worker | Grafana **Worker down**; CLAIMED players requeue after ~5s; Jaeger traces stop from that instance |
| `ALLOC_FAIL_RATE=1` | Allocation failures, `MATCH_CANCELLED` / `REQUEUED`, Grafana allocation alert |
| `docker compose pause redis` | `/readyz` 503, `matchmaking_ready{dep="redis"}=0` |
| Close the lobby tab | WebSocket count drops |

## Tests and CI

```bash
docker compose --profile test run --rm test
```

GitHub Actions (`.github/workflows/ci.yml`): `gofmt`, `go vet`, `go test`, image builds, migrate up → down 1 → up.

## Layout

- `cmd/api` — REST + WebSocket server; outbox relay + stream `XREAD`; `/metrics` + `/readyz`
- `cmd/worker` — match loop + allocate/accept-timeout/complete ticks; metrics on `:9090`
- `cmd/allocator` — simulated 20-server fleet (`POST /allocate`, `/release`)
- `internal/obs` — Prometheus metrics, OpenTelemetry traces, readiness
- `internal/matchmaking` — join/leave/status, expanding MMR + ping windows, party packing, snake-draft teams, match lifecycle
- `internal/gameserver` — allocator HTTP client + handler
- `internal/notification` — WebSocket hub + Redis Streams
- `internal/party` — party domain
- `internal/queue` — Redis queue, Lua join/leave/claim/commit/lease/requeue
- `internal/repository` — Postgres (matches, servers, outbox)
- `migrations/` — schema + seed players + 20 `gs-*` servers
- `deploy/observability/` — Prometheus scrape, Grafana dashboard + alerts
- `deploy/k8s/` — kind cluster + Kubernetes manifests
- `load/` — k6 script + synthetic player seed
- `web/` — React lobby (Vite); built in the frontend image
- `docker/` — Dockerfiles (API, worker, allocator, migrations, frontend)

Code changes: rebuild with `docker compose up --build api worker allocator`. UI changes: `docker compose up --build frontend`.
