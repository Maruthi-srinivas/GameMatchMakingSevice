# BEMATCHSERVICE — Project Architecture Handbook

**Document type:** reverse-engineered engineering handbook for interview preparation  
**Codebase version:** V6 (multiple matchmaking workers, atomic `CLAIMED` leases, optional `Idempotency-Key`)  
**Repository:** `bematchservice` (`go 1.23.0`)  
**Generated from:** every source file, migration, Dockerfile, compose file, test, and config in this repo  

This document is the interview-ready explanation of the system. It is not a README rewrite. Every claim is grounded in a file path. When a common production component does not exist here, that absence is stated explicitly.

**Cross-reference map**

| Topic | Sections |
|---|---|
| What the product is | 1, 4, 28, 31 |
| Request path | 5, 7, 20, 36 |
| Worker / matching | 6, 11, 19, 29 |
| Redis / Lua | 10, 11, 12 |
| Postgres schema | 9 |
| Frontend lobby | 2, 5, 28 |
| Interview Q&A | 30, 31 |
| Tradeoffs / scaling | 23–25, 33 |

---

# 1. Executive Summary

## What this project does

BEMATCHSERVICE is a **Docker-first 5v5 ranked matchmaking backend** plus a cinematic React lobby. Players (seeded demo agents) join a regional queue. A background worker periodically scans Redis, packs 10 players (solo or party units) whose MMR and ping fall inside expanding windows, atomically **claims** them with a short lease, persists a match in PostgreSQL, then **commits** them to `MATCHED` and broadcasts `MATCH_FOUND` over Redis pub/sub to WebSocket clients.

There is **no real game**. There is **no login**. There is **no dedicated game-server allocator**. The “game” ends at the MATCH FOUND screen. Returning to lobby releases **only the current player** back to `IDLE`; the other nine stay `MATCHED` until they return or Redis is wiped.

## Business problem it solves

Competitive games need a matchmaker that:

1. Groups 10 players of similar skill (MMR / rating).
2. Groups them by region so NA never fights EU.
3. Groups them by ping so a 25ms player is not paired with a 170ms player unless they have waited long enough.
4. Keeps pre-made parties on the **same team**.
5. Survives worker crashes without double-matching the same 10 players.
6. Gives the client a live “searching…” experience (WebSocket) with HTTP poll as fallback.

This repo is a **teaching / portfolio / interview system** that implements those constraints with production-shaped patterns (Lua atomicity, leases, expanding skill/ping windows, snake draft, party packing) on a tiny seed dataset of 25 agents.

## Target users

| User | How they use it |
|---|---|
| Demo player in the lobby UI (`http://localhost:3000`) | Pick an agent, invite same-region idle friends, click Find Match, watch MATCH FOUND |
| API consumer / interviewer using curl | Join 10 UUIDs, poll status, fetch match |
| Operator | `docker compose up --build --scale worker=2`, kill a worker, watch leases expire |

There are no real accounts. Identity is a well-known UUID such as `00000000-0000-4000-8000-000000000001`.

## Core features

- REST API for join / leave / return / status / players / matches / parties (`internal/http/server.go`)
- WebSocket events: `QUEUE_JOINED`, `QUEUE_UPDATED`, `MATCH_FOUND` (`internal/notification/event.go`)
- Redis hot state + Lua scripts for join, leave, claim, commit, release, expire, renew (`internal/queue/scripts.go`)
- Expanding MMR and latency windows (`internal/matchmaking/engine.go`)
- Party packing (max 5) kept on one team (`AssignPartyTeams`)
- Snake-draft team assignment for all-solo matches (`SnakeTeams`)
- Match quality score persisted on the match row
- Optional HTTP `Idempotency-Key` on JOIN/LEAVE (`internal/http/server.go` `respondIdempotent`)
- Horizontal worker scaling via atomic all-or-nothing claims
- React lobby that **silently fills remaining seats** with similar-rated idle agents so a 5v5 can form from a 25-player seed pool (`web/src/lib/fill.js`)

## Why this architecture was chosen

The stack is a **two-process Go service + Redis + Postgres + nginx SPA**, not a microservice mesh.

| Decision | Why |
|---|---|
| Split API and worker into two binaries, one image | API is request-driven; matching is a ticker loop. They scale independently (`docker-compose.yml` `command: ["/app/api"]` vs `["/app/worker"]`). |
| Redis for queue + player state | Need sub-millisecond ZSET + atomic Lua. Postgres cannot cheaply implement “claim 10 or none” under concurrent workers. |
| Postgres for players, parties, matches | Durable identity and match history. Restarting Redis drops queues by design; match rows survive. |
| Redis pub/sub (not Kafka / Streams) | V6 explicitly: events stay on pub/sub. Fan-out to local WebSocket hub is enough for a demo. |
| Lua scripts | Join, leave, and claim must be race-free. Lua runs atomically on one Redis keyspace. |
| Claim lease (`CLAIMED` + `claims:expiring`) | If a worker dies after claiming and before commit, players return to `QUEUED` when the lease expires. |
| nginx in front of the SPA | Same origin: UI on `:3000` proxies `/matchmaking`, `/ws`, etc. to `api:8080`. No CORS. |
| No auth | Interview/demo system. `player_id` is a UUID in the body. |

Interview one-liner: *“Hot path in Redis with Lua for atomic state transitions; cold path in Postgres for durable matches; workers compete with leased claims; clients get pub/sub over WebSocket with HTTP status as the source of truth.”*

## Technology stack overview

| Layer | Technology | Version (from repo) |
|---|---|---|
| API / worker language | Go | 1.23.0 (`go.mod`) |
| HTTP | `net/http` ServeMux (Go 1.22+ method+path patterns) | stdlib |
| WebSocket | `github.com/gorilla/websocket` | v1.5.3 |
| Postgres driver | `github.com/jackc/pgx/v5` | v5.7.2 |
| Redis client | `github.com/redis/go-redis/v9` | v9.7.0 |
| UUID | `github.com/google/uuid` | v1.6.0 |
| Database | PostgreSQL | 16-alpine |
| Cache / queue / pubsub | Redis | 7-alpine |
| Migrations | `migrate/migrate` | v4.18.3 |
| Frontend | React + Vite | React 18.3.1, Vite 6.0.11, Node 22-alpine |
| Reverse proxy / static | nginx | 1.27-alpine |
| Orchestration | Docker Compose | `docker-compose.yml` |
| Logging | `log/slog` text handler | stdlib |

**Does not exist in this repo:** Kafka, RabbitMQ, Redis Streams, Kubernetes, Terraform, GitHub Actions, JWT, OAuth, OpenAPI/Swagger codegen, Prisma/GORM, gRPC, TLS termination, rate limiting, Prometheus, Elasticsearch.

## Elevator pitch (interview paragraph)

“BEMATCHSERVICE is a 5v5 ranked matchmaking system. Players enqueue into a Redis sorted set keyed by game mode and region. A worker ticks every 500ms, reads the oldest N candidates, applies expanding MMR and ping windows, packs parties so a pre-made group stays on one team, then runs a Lua script that either claims all ten players as `CLAIMED` with a 5-second lease or claims none. After Postgres insert, another Lua script commits them to `MATCHED` and we publish `MATCH_FOUND` on Redis pub/sub so every API replica’s WebSocket hub can push to the right sockets. If the worker crashes mid-claim, the lease expires and another worker requeues them. The lobby is a Vite React app behind nginx that proxies the API so the browser never talks cross-origin.”

---

# 2. Repository Overview

## Complete folder tree

```
BEMATCHSERVICE/
├── .dockerignore
├── .env.example
├── .gitignore
├── Makefile
├── README.md
├── PROJECT_ARCHITECTURE_HANDBOOK.md   (this file)
├── docker-compose.yml
├── go.mod
├── go.sum
├── cmd/
│   ├── api/main.go                    # REST + WebSocket process
│   └── worker/main.go                 # match loop process
├── internal/
│   ├── config/config.go               # env → Config
│   ├── http/
│   │   ├── server.go                  # routes, JSON, idempotency
│   │   └── ws.go                      # WebSocket upgrade
│   ├── match/match.go                 # match domain types
│   ├── matchmaking/
│   │   ├── service.go                 # join/leave/party/status
│   │   ├── engine.go                  # MMR, ping, packing, teams
│   │   ├── worker.go                  # ticker, claim, persist, commit
│   │   └── engine_test.go
│   ├── notification/
│   │   ├── event.go                   # event types + Recipients()
│   │   ├── hub.go                     # in-process WS fan-out
│   │   └── bus.go                     # Redis pub/sub + presence
│   ├── party/party.go                 # party domain
│   ├── player/player.go               # player domain
│   ├── queue/
│   │   ├── store.go                   # Redis API
│   │   ├── scripts.go                 # Lua + status constants
│   │   ├── idem.go                    # Idempotency-Key storage
│   │   ├── claim_test.go
│   │   └── return_test.go
│   └── repository/
│       ├── db.go                      # pgx pool
│       ├── errors.go
│       ├── player.go
│       ├── match.go
│       └── party.go
├── migrations/
│   ├── 000001_init.up.sql / .down.sql
│   ├── 000002_v3_v4.up.sql / .down.sql
│   ├── 000003_v5.up.sql / .down.sql
│   └── 000004_eu_pool.up.sql / .down.sql
├── docker/
│   ├── backend/Dockerfile             # builds api + worker
│   ├── frontend/Dockerfile
│   ├── frontend/nginx.conf
│   └── migrations/Dockerfile
├── docs/
│   └── api.md                         # human OpenAPI substitute
├── web/
│   ├── index.html
│   ├── package.json
│   ├── package-lock.json
│   ├── vite.config.js
│   └── src/
│       ├── main.jsx
│       ├── App.jsx
│       ├── api/client.js, ws.js
│       ├── data/roster.js
│       ├── lib/fill.js
│       ├── hooks/useQueue.js, useParty.js, useRosterStatus.js
│       ├── views/PlayerSelect.jsx, Lobby.jsx, MatchFound.jsx
│       ├── components/AgentCard.jsx, PartyRail.jsx,
│       │              FriendsPanel.jsx, QueueOverlay.jsx
│       └── styles/theme.css
```

**Not present:** `.github/`, `k8s/`, `terraform/`, `proto/`, `openapi.yaml`, `nginx/` at repo root (nginx lives under `docker/frontend/`).

## Folder purposes

### `cmd/`

Entry points. Go convention: thin `main` that wires dependencies.

- **`cmd/api`:** load config, Postgres pool, Redis, Hub, Bus, Service, HTTP server, graceful shutdown on SIGINT/SIGTERM (`cmd/api/main.go`).
- **`cmd/worker`:** same data stores, then `matchmaking.NewWorker(...).Run(ctx)` (`cmd/worker/main.go`). No HTTP.

**Dependencies:** everything under `internal/`. No other `cmd` packages.

### `internal/`

Private application code (Go `internal` cannot be imported from outside this module). Layered as:

`http` → `matchmaking.Service` → `queue` / `repository` / `notification`  
`matchmaking.Worker` → `queue` / `repository` / `notification` / `engine`  
`player`, `match`, `party` are pure domain structs with no I/O.

### `migrations/`

golang-migrate numbered SQL. Applied once by the `migrations` Compose service before API/worker start.

### `docker/`

All Dockerfiles. Backend image contains **both** binaries; Compose selects which to run.

### `web/`

Vite React SPA. Built inside the frontend image; `web/node_modules` and `web/dist` are gitignored.

### `docs/`

Hand-written API contract (`docs/api.md`). This is the closest thing to OpenAPI.

### Root files

| File | Responsibility |
|---|---|
| `docker-compose.yml` | Full stack: postgres, redis, migrations, api, worker, frontend, optional test |
| `.env.example` | Documented env vars (no secrets beyond demo password `matchmaking`) |
| `Makefile` | Thin wrappers: `up`, `up-workers`, `test`, logs |
| `go.mod` / `go.sum` | Module `bematchservice` and pinned deps |
| `.dockerignore` | Keeps `.git`, `*.md`, `.env`, `web/node_modules` out of build context |
| `.gitignore` | `.env`, IDE folders, `tmp/`, `bin/`, frontend artifacts |

---

# 3. Technology Stack Deep Dive

## Go 1.23.0

- **Why:** Single static binary, excellent concurrency for the worker ticker and WebSocket hub, first-class Redis Lua via go-redis.
- **Role:** Both processes.
- **Alternatives:** Node/Nest (weaker for CPU-ish packing + Lua orchestration), Java/Spring (heavier for a demo), Rust (more ceremony).
- **Interview:** “We used Go because the matchmaker is a concurrent loop plus HTTP, and we wanted one language for API and worker sharing `internal/` packages.”

## Docker / Docker Compose

- **Why:** README constraint: host only needs Docker. No local Go/Node/Redis/Postgres.
- **Role:** Service graph, healthchecks, one-shot migrations, `--scale worker=N`.
- **Alternatives:** Kubernetes (overkill), Nix, local brew installs.
- **Interview:** “Compose encodes startup order: postgres healthy → migrate up → api/worker. Worker has no `container_name` so we can scale replicas.”

## Nginx 1.27-alpine

- **Why:** Serve the Vite `dist/` and reverse-proxy API/WS on the same origin (`:3000`).
- **Role:** SPA `try_files` + `proxy_pass http://api:8080` for REST and WebSocket upgrade.
- **Alternatives:** Caddy, Traefik, Vite-only in prod (not used). Compose `frontend` is the only nginx.
- **Interview:** “Same-origin proxy removes CORS. WebSocket location sets `Upgrade` and 3600s timeouts.”

## PostgreSQL 16-alpine

- **Why:** Durable players, parties, matches. ACID insert of match + 10 `match_players` in one transaction (`internal/repository/match.go`).
- **Role:** Source of truth for profiles and completed matches. **Not** the live queue.
- **Alternatives:** MySQL (equivalent), Mongo (weaker for relational match_players), storing matches only in Redis (lost on flush).
- **Interview:** “Postgres is the system of record for ‘this match happened.’ Redis is ephemeral player state.”

## Redis 7-alpine

- **Why:** Sorted sets (queue ordered by join time), hashes (player state), atomic Lua, pub/sub, cheap TTLs, presence keys.
- **Role:** Queue, state machine, claims, idempotency records, event bus, WS presence.
- **Alternatives:** Kafka (durable log, not a queue of people), Redis Streams (V6 explicitly unused), Postgres `SKIP LOCKED` (possible but slower and harder for expanding windows).
- **Interview:** “Redis is the matchmaking hot store. Lua makes ‘all 10 CLAIMED or none’ a single atomic operation, which is how two workers don’t persist the same players.”

## pgx v5.7.2

- **Why:** Native PostgreSQL driver with connection pool (`pgxpool`). No ORM.
- **Role:** Parameterized SQL in `internal/repository/*`.
- **Alternatives:** database/sql + lib/pq, GORM, sqlc.
- **Interview:** “We used pgx pool and hand-written SQL. `$1` placeholders prevent SQL injection. There’s no ORM.”

## go-redis v9.7.0

- **Why:** Script objects (`redis.NewScript`) cache EVALSHA.
- **Role:** Entire `internal/queue` and `internal/notification/bus.go`.
- **Alternatives:** redigo, rueidis.

## gorilla/websocket v1.5.3

- **Why:** Stdlib has no production WebSocket helper.
- **Role:** Upgrade in `internal/http/ws.go`, write pump in `hub.go`.
- **Alternatives:** nhooyr/websocket, gobwas.

## google/uuid v1.6.0

Player IDs, match IDs, party IDs, claim tokens.

## golang-migrate v4.18.3

Image `migrate/migrate:v4.18.3` runs `up` against `postgres://...`. Version table `schema_migrations` is managed by the tool (not in our SQL files).

## React 18.3.1 + Vite 6.0.11

- **Why:** Fast SPA for a game-like lobby. Vite proxies in local `npm run dev`; production uses nginx.
- **Role:** Agent select, party invites, queue overlay, MATCH FOUND board.
- **Fonts:** `@fontsource/orbitron`, `@fontsource/dm-sans`.

## Node 22-alpine (build only)

Frontend Docker stage runs `npm ci` + `npm run build`. Runtime is nginx, not Node.

## Alpine Linux

Builder `golang:1.23-alpine`, runtime `alpine:3.20` with `wget` for API healthcheck.

## slog (stdlib)

Text handler to stdout. No JSON logs, no correlation IDs, no OpenTelemetry.

## JWT / OAuth / sessions

**Do not exist.** Identification is `player_id` UUID. See section 8.

## RabbitMQ / Kafka / gRPC / WebSockets-as-protocol-beyond-events

Kafka/Rabbit/gRPC: **absent**. WebSockets: used only for server → client event push; client read loop discards incoming messages except keepalive pongs.

---

# 4. System Architecture

## High-level architecture

```mermaid
flowchart TB
  subgraph browser [Browser]
    UI[React lobby :3000]
  end

  subgraph compose [Docker Compose matchmaking-net]
    NGINX[nginx frontend]
    API[Go API :8080]
    W1[Go Worker replica]
    W2[Go Worker replica]
    REDIS[(Redis 7)]
    PG[(PostgreSQL 16)]
    MIG[migrate once]
  end

  UI -->|HTTP + WS same origin| NGINX
  NGINX -->|proxy_pass REST/WS| API
  MIG -->|SQL up| PG
  API -->|pgx| PG
  API -->|go-redis Lua + GET| REDIS
  API -->|PUBLISH matchmaking:events| REDIS
  API -->|SUBSCRIBE| REDIS
  W1 -->|Candidates ZRANGE| REDIS
  W1 -->|Claim/Commit Lua| REDIS
  W1 -->|INSERT matches| PG
  W1 -->|PUBLISH MATCH_FOUND| REDIS
  W2 -->|same| REDIS
  W2 -->|same| PG
```

### Every arrow explained

| Arrow | Protocol | Why it exists |
|---|---|---|
| Browser → nginx `:3000` | HTTP / WS | User loads SPA; `fetch('/matchmaking/join')` and `ws://host/ws/matchmaking` stay on 3000 |
| nginx → api `:8080` | HTTP/1.1 proxy | `docker/frontend/nginx.conf` locations |
| nginx → static files | disk | Vite `dist` copied to `/usr/share/nginx/html` |
| migrations → postgres | SQL | Must finish before API/worker (`service_completed_successfully`) |
| API → postgres | TCP 5432 | Player/party/match reads and party writes |
| API → Redis | TCP 6379 | Join/leave/status/idempotency/presence |
| API subscribe → Redis | pub/sub | So MATCH_FOUND from a **worker** reaches sockets on the **API** process |
| Worker → Redis | TCP | Sweep expired claims, ZRANGE candidates, Claim/Commit/Release/Renew |
| Worker → postgres | TCP | `MatchRepo.Create`, `PartyRepo.SetStatus` MATCHED |
| Worker → Redis PUBLISH | pub/sub | `MATCH_FOUND` after successful commit |
| Direct browser → api `:8080` | HTTP | Documented in README for curl; UI does not use this in Docker |

External systems: **none**. No email, no payment, no game servers, no IdP.

## Service communication

```mermaid
flowchart LR
  subgraph sync [Synchronous]
    C[Client] --> A[API]
    A --> Q[Redis queue/state]
    A --> D[Postgres]
  end
  subgraph async [Asynchronous]
    W[Worker] --> Q
    W --> D
    W --> P[Redis pub/sub]
    P --> A
    A --> WS[WebSocket clients]
  end
```

API never calls the worker. Worker never exposes HTTP. They couple only through Redis + Postgres.

## Client-server flow (lobby Find Match)

1. UI `POST /parties` (auto on agent select).
2. Optional invites `POST /parties/{id}/members`.
3. `POST /matchmaking/join` for the leader (queues whole party via Lua `joinMany`).
4. UI `pickFillers` then join idle agents until 10 in-region.
5. Worker tick: select, claim, persist, commit, publish.
6. Hub dispatches `MATCH_FOUND`; UI also polls status every 1s while searching.

## Process vs container map

| Compose service | Binary / image | Replicas |
|---|---|---|
| `postgres` | official postgres:16-alpine | 1, named `matchmaking-postgres` |
| `redis` | official redis:7-alpine | 1, named `matchmaking-redis` |
| `migrations` | migrate/migrate | 1, exits 0 |
| `api` | `/app/api` | 1, named `matchmaking-api` |
| `worker` | `/app/worker` | N via `--scale` (no `container_name`) |
| `frontend` | nginx | 1, named `matchmaking-frontend` |
| `test` | golang:1.23-alpine | profile `test` only |

---

# 5. Complete Request Lifecycle

There is no login. The analogous “session start” is **agent select + join queue**. Each major feature is traced below.

## 5.1 Health check

1. Docker healthcheck: `wget -qO- http://127.0.0.1:8080/healthz` inside the API container.
2. `ServeMux` matches `GET /healthz`.
3. `withLog` records duration.
4. `healthz` writes `{"status":"ok"}`. **No Redis/Postgres check** — liveness, not readiness.

## 5.2 Join queue (`POST /matchmaking/join`)

```mermaid
sequenceDiagram
  participant B as Browser / curl
  participant N as nginx (optional)
  participant H as withLog + join handler
  participant I as respondIdempotent
  participant S as matchmaking.Service
  participant P as PlayerRepo
  participant Y as PartyRepo
  participant Q as queue.Store Lua
  participant R as Redis
  participant Bus as notification.Bus

  B->>N: POST /matchmaking/join JSON
  N->>H: proxy
  H->>H: decodeJSON LimitReader 1MB, UUID, mode, region
  H->>I: Idempotency-Key?
  alt key hit same fingerprint
    I-->>B: stored status + body
  else key miss or no header
    I->>S: Join(ctx, playerID, mode, region)
    S->>P: Get player
    S->>Y: ActiveByPlayer
    alt member not leader
      S-->>H: ErrMemberCannotJoin
    else leader or solo
      S->>Q: JoinParty members
      Q->>R: join.lua or joinMany.lua
      R-->>Q: OK / IDEMPOTENT / CONFLICT
      opt party
        S->>Y: SetStatus QUEUED
      end
      S->>Bus: QUEUE_JOINED per member + QUEUE_UPDATED
      Bus->>R: PUBLISH matchmaking:events
    end
    I->>Q: IdemSet 10m
    H-->>B: 200 QUEUED or 4xx/5xx
  end
```

**Browser:** `web/src/api/client.js` `api("POST", "/matchmaking/join", {player_id, game_mode, region})`. No auth header. Fillers are extra join calls from `useQueue.findMatch`.

**nginx:** `location /matchmaking/` `proxy_pass http://api:8080` (URI is forwarded as `/matchmaking/join`).

**Routing:** Go 1.22 pattern `POST /matchmaking/join`.

**Middleware:** only `withLog` (no auth, CORS, rate limit).

**Controller:** `Server.join` — JSON decode, UUID parse, require `game_mode` and `region`.

**Idempotency wrapper:** if `Idempotency-Key` set and ≤128 chars, `IdemGet`; mismatch → 409; else run handler then `IdemSet`.

**Service:** load player (404 if missing); if in OPEN/QUEUED party and not leader → 409 `ErrMemberCannotJoin`; if party size > 5 → 400; else Lua join all members with same `joinedAt` and `party_id`.

**Redis Lua (`joinLua` / `joinManyLua`):**

- `MATCHED` or `CLAIMED` → `CONFLICT`
- `QUEUED` same mode+region → `IDEMPOTENT` (no second ZADD)
- `QUEUED` different mode/region → `CONFLICT`
- else HSET `player_state:{id}` QUEUED, ZADD `queue:{mode}:{region}` score=`joinedAt`, HSET `queue_entry:{id}`, EXPIRE both with `QUEUE_TTL_SECONDS` (default 1800)

**Cache:** Redis **is** the live state, not a cache of Postgres.

**Queue (message broker):** none. The “queue” is a Redis ZSET.

**Response:** `{player_id, status: QUEUED, game_mode, region}` plus optional `party_id` via `toStatusResponse`.

## 5.3 Leave queue (`POST /matchmaking/leave`)

Same HTTP/idempotency shell. Service: if queued party and actor is not leader → `ErrMemberCannotLeave`. Leader leave uses `LeaveMany` on all member IDs, then party status back to `OPEN`. Lua deletes state/entry and `ZREM`. `CLAIMED`/`MATCHED` → conflict (must wait or use `/return` after MATCHED). Publishes `QUEUE_UPDATED`.

## 5.4 Return to lobby (`POST /matchmaking/return`)

**No Idempotency-Key path.** `returnLua`: `QUEUED`/`CLAIMED` → CONFLICT; `MATCHED` → DEL keys → OK; missing → IDLE (idempotent). Does **not** update Postgres match rows. Other players stay MATCHED.

## 5.5 Status poll (`GET /matchmaking/status?player_id=`)

Validate UUID → player exists in Postgres → `HGETALL player_state:{id}` → if empty, `IDLE`. If Redis `party_id` empty, overlay active party from Postgres. Used by `useRosterStatus` every 2s for **all 25 agents** and by `useQueue` every 1s while searching.

## 5.6 Get player / get match

`GET /players/{playerId}` — Postgres only.  
`GET /matches/{matchId}` — join matches + match_players + players, group into two teams, compute avg_rating in the handler.

## 5.7 WebSocket (`GET /ws/matchmaking?player_id=`)

Upgrade after player exists. `CheckOrigin: true`. Register hub client, `SetPresence` `ws_session:{id}` TTL 90s. Read loop keeps connection; pong refreshes deadline + presence. Write pump sends events + ping every 30s.

## 5.8 Party CRUD

Create: insert party OPEN + leader member (transaction).  
Add: only OPEN, max 5, player exists, not already in OPEN/QUEUED party.  
Remove: not while QUEUED; leader or self; removing leader disbands.  
Disband: leader only; if QUEUED, `LeaveMany` then DISBANDED.

## 5.9 Match creation (not an HTTP request)

Worker-driven. See sections 6 and 11. HTTP clients observe it via WS + status.

---

# 6. Every Service Explained

This repo is **not** a microservice fleet. There are two Go programs and supporting containers.

## 6.1 API service (`cmd/api`)

### Purpose

Accept HTTP/WS, mutate Redis queue state, persist parties, read matches/players, fan in pub/sub to sockets.

### Startup flow

```mermaid
sequenceDiagram
  participant OS as Process
  participant C as config.Load
  participant PG as repository.NewPool
  participant RD as queue.NewClient
  participant Q as queue.New
  participant H as notification.Hub
  participant B as notification.Bus
  participant S as matchmaking.NewService
  participant HTTP as http.Server

  OS->>C: env
  OS->>PG: DATABASE_URL ping
  OS->>RD: REDIS_ADDR
  OS->>Q: Ping
  OS->>H: NewHub; go Hub.Run
  OS->>B: go Bus.Subscribe(ctx, hub)
  OS->>S: wire repos + queue + bus
  OS->>HTTP: ListenAndServe :8080
  Note over OS: SIGINT/SIGTERM → Shutdown 10s
```

### Dependency injection

Manual constructor injection. No Google Wire / fx. `httpapi.New(svc, hub, bus, q, log)` stores pointers on `Server`. `EventPublisher` interface on the service lets tests stub the bus (production uses `*notification.Bus`).

### Routers

`http.NewServeMux` with method+path (see section 7). Wrapped by `withLog`.

### Shutdown

`signal.NotifyContext` SIGINT/SIGTERM → `srv.Shutdown` 10s. Defers `pool.Close()`, `rdb.Close()`. Hub `Run` has **no cancel** — it dies with the process. Subscribe exits on ctx.Done.

## 6.2 Worker service (`cmd/worker`)

### Purpose

Form matches without blocking HTTP.

### Startup

Same config/pool/redis ping, then `Worker.Run`: ticker `WORKER_TICK_MS` (500). Each tick: `SweepExpired` then `processQueue` for each `QUEUES` entry (`ranked_5v5:na`, `ranked_5v5:eu`).

### Claim / persist / commit

```mermaid
sequenceDiagram
  participant T as ticker
  participant W as Worker
  participant Q as Redis Lua
  participant PG as MatchRepo
  participant B as Bus

  T->>W: tickOnce
  W->>Q: SweepExpired claims
  W->>Q: QueueSize; if < 10 skip
  W->>Q: Candidates window 30
  W->>W: GroupUnits / SelectPlayers or SelectUnits
  W->>Q: Claim all IDs token workerID lease
  alt claim lost
    W-->>T: retry next tick
  else claimed
    W->>W: renewWhile lease/2
    W->>PG: Create match + players TX
    alt PG fail
      W->>Q: Release → QUEUED
    else
      W->>Q: Commit CLAIMED→MATCHED
      W->>PG: parties SetStatus MATCHED
      W->>B: MATCH_FOUND
    end
  end
```

### Workers / queues

The worker **is** the consumer. Redis ZSET is the queue. No AMQP.

### Shutdown

ctx cancel → log “worker stopping” → return nil. In-flight claim: `renewWhile` stops; if commit not done, lease expires and `SweepExpired` requeues. **Not** a coordinated drain of claims.

## 6.3 Frontend nginx service

Static SPA + reverse proxy. No Go. Startup: nginx default. Shutdown: SIGTERM nginx.

## 6.4 Notification “service”

Not a process. Packages:

- **Hub:** map `playerID → set of *client`, register/unregister loop, `Dispatch` non-blocking send (buffer 16; drop + warn if full).
- **Bus:** `PUBLISH`/`SUBSCRIBE` channel `matchmaking:events`, `ws_session:{id}` presence (written, never read by matchmaking).

### Email / webhooks

**Do not exist.**

## 6.5 Postgres / Redis / migrate

Infrastructure services. Redis has no password in compose. Postgres user/password from env defaults `matchmaking`.

---

# 7. Every API Explained

Base URL in Docker UI: `http://localhost:3000` (proxied). Direct: `http://localhost:8080`. Content-Type `application/json`. Auth: **none**.

## Summary table

| Endpoint | Method | Purpose |
|---|---|---|
| `/healthz` | GET | Liveness |
| `/matchmaking/join` | POST | Enqueue player or whole party |
| `/matchmaking/leave` | POST | Dequeue player or whole party |
| `/matchmaking/return` | POST | MATCHED → IDLE for one player |
| `/matchmaking/status` | GET | Poll Redis state |
| `/players/{playerId}` | GET | Seed profile |
| `/matches/{matchId}` | GET | Teams + quality |
| `/ws/matchmaking` | GET | WebSocket events |
| `/parties` | POST | Create party |
| `/parties/{partyId}` | GET | Party + members |
| `/parties/{partyId}/members` | POST | Invite |
| `/parties/{partyId}/members/{playerId}` | DELETE | Kick / leave |
| `/parties/{partyId}/disband` | POST | Disband |

**Not in V6:** accept, cancel-match, complete, game-server allocate, `SERVER_READY`.

Error envelope: `{ "error": "message" }`. Mapping in `Server.svcStatus`.

### Shared validation

`decodeJSON`: 1 MiB limit, strip UTF-8 BOM, reject empty body. UUIDs via `uuid.Parse`.

### 7.1 GET /healthz

- Request: none
- Logic: constant OK
- curl: `curl.exe -s http://localhost:8080/healthz`

### 7.2 POST /matchmaking/join

**Request**

```json
{ "player_id": "00000000-0000-4000-8000-000000000001", "game_mode": "ranked_5v5", "region": "na" }
```

Optional header `Idempotency-Key` max 128.

**Business logic:** section 5.2. Ping is **not** in the body; worker reads `queue_entry.latency` copied from `players.latency_ms` at join time.

**curl**

```bash
curl.exe -s -X POST http://localhost:8080/matchmaking/join ^
  -H "Content-Type: application/json" ^
  -H "Idempotency-Key: join-player01-1" ^
  -d "{\"player_id\":\"00000000-0000-4000-8000-000000000001\",\"game_mode\":\"ranked_5v5\",\"region\":\"na\"}"
```

**Errors:** 400 bad JSON/UUID/missing fields; 404 player; 409 conflict / idempotency / member cannot join / already in party states via service errors; 500 logged.

### 7.3 POST /matchmaking/leave

Body `{ "player_id": "<uuid>" }`. Idempotent if already IDLE (`leaveResultIdle`). 409 if CLAIMED/MATCHED.

### 7.4 POST /matchmaking/return

Body `{ "player_id": "<uuid>" }`. 409 `player is queued; use leave instead` for QUEUED (`ErrStillQueued` — also used when Lua returns CONFLICT including CLAIMED). 404 if player missing.

### 7.5 GET /matchmaking/status

Query `player_id` required UUID. 200 with optional `game_mode`, `region`, `match_id`, `party_id`.

### 7.6 GET /players/{playerId}

Postgres. 404 `not found`. Response includes `latency_ms`, `created_at` RFC3339Nano.

### 7.7 GET /matches/{matchId}

**Quirk:** missing match returns `ErrPlayerNotFound` mapped to HTTP 404 `"not found"` (`Service.GetMatch`). Teams array always two objects. `avg_rating` computed in HTTP layer.

### 7.8 GET /ws/matchmaking?player_id=

101 Switching Protocols on success. 400 invalid UUID, 404 unknown player, 503 if hub nil (should not happen in `main`). Client should reconnect and poll status (documented in `docs/api.md`).

### 7.9 POST /parties

Body `{ "leader_id": "<uuid>" }` (or `player_id` via `firstNonEmpty`). 409 already in OPEN/QUEUED party.

### 7.10 GET /parties/{partyId}

404 if missing (including disbanded with no members — `Get` requires at least one joined row, so a disbanded party with deleted members is 404).

### 7.11 POST /parties/{partyId}/members

Body `{ "player_id": "<uuid>" }`. 409 full / not OPEN / already in party.

### 7.12 DELETE /parties/{partyId}/members/{playerId}?actor_id=

Default `actor_id` = path player (self-leave). Leader removal disbands.

### 7.13 POST /parties/{partyId}/disband

Body `{ "leader_id": "<uuid>" }`. If party QUEUED, attempts LeaveMany (ignores `queue.ErrConflict`).

---

# 8. Authentication Deep Dive

**There is no authentication subsystem.**

- No JWT, refresh tokens, sessions, cookies, API keys, OAuth, or password hashing.
- “Identity” is a client-supplied UUID that must exist in `players`.
- Anyone who can reach `:8080` or `:3000` can join as any seed agent, invite others, or return them to lobby.
- WebSocket `CheckOrigin` allows all origins (`ws.go`).
- Presence key `ws_session:{id}` is not an auth session.

## What an interviewer should say

“Auth is out of scope for V6. In production I would put an identity service in front, pass a signed JWT, and bind queue operations to `sub` rather than a raw player_id. I would also lock CORS and WebSocket origins.”

## Sequence (actual)

```mermaid
sequenceDiagram
  participant U as User
  participant UI as React
  participant API as API
  U->>UI: click agent VEX
  UI->>UI: sessionStorage bematch.me = uuid
  UI->>API: POST /parties leader_id=uuid
  Note over API: no Bearer token
```

`sessionStorage` is a **UI convenience** so refresh restores the agent. The API does not read it.

## Authorization / roles

Party “leader” is a data check (`party.IsLeader`), not RBAC. No admin role. No “only this user may join as this UUID” check.

---

# 9. Database Deep Dive

ORM: **none**. Migrations: golang-migrate SQL.

## ER diagram

```mermaid
erDiagram
  players ||--o{ match_players : "plays"
  matches ||--|{ match_players : "has"
  players ||--o{ parties : "leads"
  players ||--o{ party_members : "member"
  parties ||--|{ party_members : "has"

  players {
    uuid id PK
    text username UK
    int rating
    text region
    int latency_ms
    timestamptz created_at
  }
  matches {
    uuid id PK
    text game_mode
    text region
    text status
    int quality_score
    int rating_spread
    int team_delta
    int avg_latency_ms
    int latency_spread
    timestamptz created_at
  }
  match_players {
    uuid match_id PK_FK
    uuid player_id PK_FK
    smallint team
    int rating_at_match
  }
  parties {
    uuid id PK
    uuid leader_id FK
    text status
    timestamptz created_at
  }
  party_members {
    uuid party_id PK_FK
    uuid player_id PK_FK
  }
```

## Tables

### `players`

**Why:** Durable demo roster. Rating and `latency_ms` feed the matcher at join time (copied into Redis; later rating changes in SQL would not affect an already-queued entry).

| Column | Type | Notes |
|---|---|---|
| id | UUID PK | Deterministic seed UUIDs |
| username | TEXT UNIQUE NOT NULL | `player01` … `player25` |
| rating | INTEGER NOT NULL | MMR |
| region | TEXT NOT NULL | `na` or `eu` |
| latency_ms | INTEGER NOT NULL DEFAULT 50 | Added in `000003_v5` |
| created_at | TIMESTAMPTZ DEFAULT now() | |

No index besides PK/unique. 25 rows. No FK from Redis (Redis is not in SQL).

### `matches`

**Why:** Immutable record of a formed 5v5. Status written as `MATCHED` (`match.StatusMatched`). No later status updates in code (no COMPLETED).

| Column | Source |
|---|---|
| id | Worker `uuid.New()` |
| game_mode, region | Queue being processed |
| status | `MATCHED` |
| quality_score, rating_spread, team_delta | `ComputeQuality` |
| avg_latency_ms, latency_spread | same |
| created_at | DB default |

### `match_players`

**Why:** Team assignment and rating snapshot.

PK `(match_id, player_id)`. FK to matches and players. Index `match_players_player_id_idx`. `team` SMALLINT 1 or 2. **No unique constraint preventing a player from appearing in multiple historical matches** (correct: they can play many games). Live uniqueness is Redis `MATCHED` until return.

### `parties`

**Why:** Premade groups. Status `OPEN` | `QUEUED` | `MATCHED` | `DISBANDED`. Index `parties_leader_id_idx`. Leader FK → players.

### `party_members`

PK `(party_id, player_id)`. `ON DELETE CASCADE` from parties — but `Disband` **deletes members then sets DISBANDED**, it does not DELETE the party row. Index `party_members_player_id_idx`.

**Gap:** no unique “a player can be in at most one OPEN/QUEUED party” constraint. Enforced in application (`ActiveByPlayer` + `ErrAlreadyInParty`). Race: two concurrent creates could theoretically insert two parties; no `EXCLUDE`/`UNIQUE` partial index.

## Migrations timeline

| File | Effect |
|---|---|
| `000001_init` | players, matches, match_players; 20 NA players ratings 800–1940 |
| `000002_v3_v4` | quality columns; parties tables |
| `000003_v5` | latency columns; **reshape seed** to 15 NA (10 low ping, 5 high ping) + 5 EU |
| `000004_eu_pool` | players 21–25 EU so EU can fill 10 |

Down migrations reverse this. `000004` down also deletes related party/match rows for those IDs.

## ORM mapping

Structs: `player.Player`, `match.Match`, `match.Player`, `party.Party`, `party.Member`. Scanned in repos. No tags except JSON on notification events.

---

# 10. Redis Deep Dive

Redis is **not** a cache of Postgres. It is the **live matchmaking database**.

## Key inventory

| Key pattern | Type | Purpose | TTL |
|---|---|---|---|
| `queue:{mode}:{region}` | ZSET | Members = player UUID strings; score = `joinedAt` ms | none on the ZSET itself; members removed on leave/claim |
| `player_state:{uuid}` | HASH | status, mode, region, match_id, party_id, claim_token, worker_id | `QUEUE_TTL_SECONDS` while QUEUED; **PERSIST** while CLAIMED/MATCHED |
| `queue_entry:{uuid}` | HASH | mode, region, rating, latency, joined_at, party_id | same TTL as queue; deleted on commit |
| `claim:{matchID}` | HASH | token, worker_id, match_id, queue, players (space-separated) | PEXPIREAT lease+60s |
| `claims:expiring` | ZSET | score = lease expire ms, member = matchID | managed by claim/renew/expire |
| `idem:{key}` | STRING | JSON `IdempotencyRecord` | 10 minutes (`idem.go`) |
| `ws_session:{playerID}` | STRING | `"1"` presence | 90s on connect/pong |
| Pub/sub `matchmaking:events` | channel | Event JSON | n/a |

## “Caching strategy”

There is **no** cache-aside of SQL. Status is Redis-only. Player profile is always SQL. After MATCHED, `player_state` is persisted without TTL so restarting the **API** still shows MATCHED; **restarting Redis** drops it (README).

## TTL / invalidation

- Queue TTL 1800s: abandoned QUEUED players expire (hash TTL). **The ZSET member may become stale** if only the hash expires — `Candidates` skips empty `queue_entry`. Sweep does not ZREMs orphaned ZSET members except via leave/claim.
- Claim lease default 5000ms; worker renews every `lease/2`.
- Expire Lua: if `claims:expiring` score ≤ now, re-ZADD players as QUEUED with original `joined_at`.
- Commit deletes `queue_entry` and claim key; player_state stays MATCHED with PERSIST.
- Return/leave DEL state+entry.

## Performance benefits

ZRANGE first 30 is O(log N + 30). Candidate enrichment is 30 HGETALLs (could be a pipeline; currently sequential in `Candidates`). Lua claim is O(players) with no race.

## Presence

Set on WS connect/pong, deleted on unregister. **No reader** in the repo. Dead-ish feature / future hook.

---

# 11. Message Queue Deep Dive

**RabbitMQ: does not exist. Kafka: does not exist. Redis Streams: do not exist.**

The closest analog:

1. **Player matchmaking queue** = Redis ZSET (not a message queue).
2. **Event bus** = Redis pub/sub (fire-and-forget; if API is down, event is lost; clients poll).

## Pub/sub flow

```mermaid
flowchart LR
  API[API Join/Leave] -->|PUBLISH| CH[matchmaking:events]
  WR[Worker MATCH_FOUND] -->|PUBLISH| CH
  CH --> SUB[API Bus.Subscribe]
  SUB --> HUB[Hub.Dispatch]
  HUB --> C1[WS player A]
  HUB --> C2[WS player B]
```

- **Producer:** `Bus.Publish` (`service.go` join/leave updates; `worker.go` match found).
- **Consumer:** only the API process’s Subscribe goroutine.
- **Exchange / routing key:** N/A. Single channel name constant `notification.Channel`.
- **Ack / retry / DLQ:** none. Publish errors ignored (`_ = s.bus.Publish`). Subscribe unmarshal errors logged and skipped.
- **At-least-once:** not guaranteed. Pub/sub is at-most-once for connected subscribers.

## Claim “queue” semantics (leases)

```mermaid
stateDiagram-v2
  [*] --> IDLE
  IDLE --> QUEUED: join Lua
  QUEUED --> IDLE: leave Lua
  QUEUED --> CLAIMED: claim Lua all-or-nothing
  CLAIMED --> QUEUED: release / expire lease
  CLAIMED --> MATCHED: commit Lua
  MATCHED --> IDLE: return Lua
```

Two workers: first Claim returns 1; second finds status ≠ QUEUED → 0 → `ErrClaimFailed` → log “claim lost, will retry”.

Token must match on Commit/Release/Renew so a late worker cannot commit another’s claim.

---

# 12. Docker Deep Dive

## `docker/backend/Dockerfile`

**Stage 1 `golang:1.23-alpine`**

1. `apk add ca-certificates git`
2. `COPY go.mod` then `COPY . .` (full context; `.dockerignore` excludes md, git, env)
3. `go mod tidy` **at build time** then `CGO_ENABLED=0 GOOS=linux` build `cmd/api` and `cmd/worker` to `/out/`

**Layer caching note:** copying the whole tree before `go mod download` means any Go file change invalidates tidy+build. `go.sum` is in the repo so tidy should be stable.

**Stage 2 `alpine:3.20`**

- `wget` for healthcheck
- Copy both binaries
- `EXPOSE 8080`
- `CMD ["/app/api"]` — overridden by Compose for worker

## `docker/frontend/Dockerfile`

1. `node:22-alpine`: `npm ci` from `web/package-lock.json`, copy `web/`, `npm run build`
2. `nginx:1.27-alpine`: copy `nginx.conf` as `default.conf`, copy `dist`

Good cache: lockfile copy before source.

## `docker/migrations/Dockerfile`

`FROM migrate/migrate:v4.18.3` + `COPY migrations /migrations`. Compose command: `-path=/migrations -database postgres://... up`.

## `docker-compose.yml`

**Network:** `matchmaking-net` named.

**Volume:** `postgres_data`. Redis is **ephemeral** (no volume).

**Healthchecks:** postgres `pg_isready`; redis `PING`; api wget healthz.

**depends_on:**

```
postgres healthy ─┬─ migrations (on-failure) ─ completed ─┬─ api ─ healthy ─ frontend
                  │                                        └─ worker
redis healthy ────┴─────────────────────────────────────────┘
```

**Startup order (typical):**

1. Pull/build images
2. Create network + volume
3. Start postgres + redis
4. Wait healthy
5. Run migrations to completion
6. Start api + worker (same image)
7. When api healthy, start frontend
8. `test` not started unless `--profile test`

**Worker scale:** no `container_name`; `make up-workers` → `--scale worker=2`.

**Restart:** postgres/redis/api/worker/frontend `unless-stopped`; migrations `on-failure`.

---

# 13. Nginx Deep Dive

File: `docker/frontend/nginx.conf`. **One `server` on port 80.** No `upstream` block (single `api:8080` Docker DNS). No SSL. `gzip off`. `server_name _`.

| Directive | Meaning |
|---|---|
| `root /usr/share/nginx/html` | Vite assets |
| `index index.html` | SPA entry |
| `location /healthz` | proxy to API (Compose frontend health does not use this; API has its own) |
| `location /matchmaking/` | REST join/leave/return/status |
| `location /players/` | profiles |
| `location /matches/` | match board |
| `location /parties` | **no trailing slash** — prefix matches `/parties` and `/parties/...` |
| `location /ws/` | Upgrade + Connection upgrade; `proxy_read/send_timeout 3600s` so nginx does not kill idle WS |
| `proxy_http_version 1.1` | required for keepalive and WS |
| `proxy_set_header Host/X-Real-IP/X-Forwarded-*` | standard forwarding |
| `location /` `try_files $uri $uri/ /index.html` | client-side routing (this app is a single view tree, still correct) |

**Load balancing:** none. One API container.

**Caching:** none (`expires` not set).

**Request flow**

```mermaid
flowchart TD
  U[User :3000] --> L{URI}
  L -->|/| S[index.html + JS]
  L -->|/matchmaking/*| A[api:8080]
  L -->|/ws/*| W[api:8080 Upgrade]
  L -->|/assets/*| F[static hashed files]
```

Local `vite.config.js` duplicates the same proxy map for `npm run dev` without Docker nginx.

---

# 14. Configuration Files

## `.env.example` / Compose environment

Never commit `.env` (gitignored). Demo password is **not a production secret**.

| Variable | Default | Purpose | Security / runtime |
|---|---|---|---|
| `POSTGRES_USER` | matchmaking | DB role | Weak demo creds; exposed in compose env |
| `POSTGRES_PASSWORD` | matchmaking | DB password | Same; `sslmode=disable` |
| `POSTGRES_DB` | matchmaking | Database name | |
| `DATABASE_URL` | postgres://matchmaking:matchmaking@postgres:5432/matchmaking?sslmode=disable | pgx DSN | Required non-empty after load; plaintext in container env |
| `REDIS_ADDR` | redis:6379 | host:port | **No AUTH** |
| `HTTP_ADDR` | `:8080` | Listen address | API only |
| `WORKER_TICK_MS` | 500 | Matcher period | Lower = more CPU / faster matches |
| `QUEUE_TTL_SECONDS` | 1800 | Redis hash TTL for queued state | |
| `CANDIDATE_WINDOW` | 30 | ZRANGE length; raised to ≥10 in worker | Larger = more HGETALL, better packing |
| `QUEUES` | `ranked_5v5:na,ranked_5v5:eu` | Worker queue list | Region isolation |
| `MMR_BASE_RANGE` | 300 | Initial ± rating window | |
| `MMR_EXPAND_EVERY_MS` | 5000 | Expand step period | |
| `MMR_EXPAND_BY` | 50 | Added to window per step | |
| `MMR_MAX_RANGE` | 2000 | Cap | Eventually anyone matches anyone in-region |
| `LATENCY_BASE_RANGE` | 50 | Initial ± ping ms | |
| `LATENCY_EXPAND_EVERY_MS` | 5000 | | |
| `LATENCY_EXPAND_BY` | 50 | | |
| `LATENCY_MAX_RANGE` | 400 | Cap | |
| `LATENCY_WEIGHT` | 2 | Cost = \|ΔMMR\| + w\|Δping\| | |
| `CLAIM_LEASE_MS` | 5000 | Claim TTL | Too low: expire during PG write; too high: stuck CLAIMED after crash |
| `WORKER_ID` | hostname | Claim owner label | Compose sets container hostname |
| `HOSTNAME` | (container) | Fallback worker ID | |

`config.Load` also accepts `WORKER_ID` / `HOSTNAME` / `os.Hostname()` / `"worker"`.

## Other configs

- `web/package.json` — scripts `dev`/`build`/`preview`
- `web/vite.config.js` — dev proxies
- `Makefile` — compose aliases
- **No** `app.yaml`, Helm, or Kubernetes ConfigMap

---

# 15. Codebase Design Patterns

| Pattern | Where | Why | Interview line |
|---|---|---|---|
| **Constructor DI** | `NewService`, `NewWorker`, `httpapi.New`, `NewHub` | Testable, explicit | “We inject Redis and repos rather than grabbing globals.” |
| **Repository** | `PlayerRepo`, `MatchRepo`, `PartyRepo` | Isolate SQL | “HTTP never writes SQL.” |
| **Domain models** | `internal/player`, `match`, `party` | No I/O in entities | “Party.IsLeader is pure.” |
| **Hexagonal-ish ports** | `EventPublisher` interface | Worker/service don’t import Redis types for events | DIP |
| **Facade** | `queue.Store` | Hides Lua and key names | “Callers see Join/Claim not EVAL.” |
| **Strategy (light)** | `HasParty` chooses `SelectUnits`+`AssignPartyTeams` vs `SelectPlayers`+`SnakeTeams` | Different algorithms | Runtime branch, not a Strategy interface |
| **Singleton (process)** | one Hub, one Bus, one Store | Natural for a process | Not the Go `sync.Once` singleton anti-pattern |
| **Observer / pub-sub** | Redis channel → Hub.Dispatch | Decouple worker from sockets | |
| **Lease / fencing token** | `claim_token` on claim | Fencing against stale workers | Classic distributed systems |
| **Idempotency key** | HTTP + Redis | Safe retries | Stripe-style |
| **State machine** | Lua status checks | Invalid transitions fail closed | |
| **Snake draft** | `snakeOrder` | Balance teams | Game industry |
| **Expanding window** | `RatingWindow` / `LatencyWindow` | Fairness vs wait | Matchmaking literature |
| **Graceful shutdown** | signal.NotifyContext | Drain HTTP | |
| **Healthcheck** | `/healthz` | Compose |
| **SPA + BFF-ish proxy** | nginx | Same origin | |

**Factory:** no abstract factories. `uuid.New` is just construction.

**Builder:** none.

**Adapter:** `toStatusResponse`, `partyJSON` adapt domain → JSON maps.

---

# 16. SOLID Principles

### SRP — mostly yes

- `engine.go` is pure matching math (good).
- `worker.go` orchestrates I/O (good).
- `server.go` is a large file: routing + JSON + error map + idempotency (SRP strain). Split would be handlers vs middleware.

### OCP — mixed

New game modes: add to `QUEUES` without code change (open). New event types require editing Event struct and UI. Matching algorithms are `if HasParty` not a plugin list.

### LSP

Small interfaces (`EventPublisher`). Repos are concrete structs, not interfaces — swapping a fake requires a wrapper or real Redis (tests skip without `REDIS_ADDR`).

### ISP

`EventPublisher` is one method — good. `Server` depends on whole Service even for healthz.

### DIP

Service depends on `EventPublisher` abstraction but **concrete** `*queue.Store` and `*repository.PlayerRepo`. Partial DIP. Worker same.

**Example DIP:**

```go
type EventPublisher interface {
	Publish(ctx context.Context, ev notification.Event) error
}
```

(`internal/matchmaking/service.go`)

**Example SRP violation:** `GetMatch` maps DB not found to `ErrPlayerNotFound` — wrong abstraction for HTTP 404.

---

# 17. Folder-by-Folder Deep Dive

### `cmd/api`

- **Public:** `main` only.
- **Deps:** config, http, matchmaking, notification, queue, repository.
- **Lifecycle:** process lifetime.

### `cmd/worker`

Same minus `internal/http`.

### `internal/config`

`Load()` reads env. `QueueRef{Mode, Region}`. Used by both binaries (API ignores worker MMR fields).

### `internal/http`

`Server` + helpers + `ws.go`. Depends on matchmaking, notification, party, queue, repository (for `ErrNotFound` in mapping).

### `internal/matchmaking`

Core product. `service.go` HTTP use cases; `engine.go` algorithms; `worker.go` loop; tests for engine only (no HTTP tests).

### `internal/queue`

Redis. `scripts.go` is the contract of the state machine. Tests need live Redis DB 15.

### `internal/repository`

pgx. `SetStatusMany` exists unused by worker (loop uses `SetStatus`).

### `internal/notification`

Hub + Bus + Event. Hub `outbound` field is **never used** (dead field).

### `internal/player`, `match`, `party`

Types + party helpers. `party.Contains` unused by services.

### `migrations/`

Schema evolution. Seed data **is** the product catalog.

### `docker/*`

Image recipes. Nested `frontend/nginx.conf` is the only nginx config.

### `web/src/api`

HTTP + WS clients. Relative URLs so nginx/vite proxy works.

### `web/src/data`

Hardcoded roster duplicating SQL seeds (names/roles are **frontend-only**; API usernames stay `player01`).

### `web/src/lib`

`pickFillers` — demo auto-queue. Not a backend feature.

### `web/src/hooks`

React lifecycle: party auto-create/disband, queue fill+WS+poll, roster status poll.

### `web/src/views` / `components` / `styles`

Presentation. `theme.css` ~650 lines of cinematic UI.

### `docs/`

API handbook for humans.

### `tmp/` gitignored

README PowerShell join script writes `tmp/join.json`.

---

# 18. Important Classes Explained

Go uses structs, not classes.

```mermaid
classDiagram
  class Server {
    svc Hub bus q log
    join leave return status
    getPlayer getMatch
    party CRUD
    wsMatchmaking
  }
  class Service {
    players matches parties queue bus
    Join Leave ReturnToLobby Status
    Party CRUD
  }
  class Worker {
    queue matches parties bus mmr
    Run tickOnce processQueue
  }
  class Store {
    rdb ttl scripts
    JoinParty LeaveMany Claim Commit
  }
  class Hub {
    clients register unregister
    Dispatch Register
  }
  class Bus {
    Publish Subscribe SetPresence
  }
  Server --> Service
  Server --> Hub
  Server --> Bus
  Server --> Store
  Service --> Store
  Service --> Bus
  Worker --> Store
  Worker --> Bus
  Hub <-- Bus
```

### `httpapi.Server`

Fields: service, hub, bus, queue, logger. Methods: one per route + `respondIdempotent`, `svcStatus`. No constructor beyond `New` returning `http.Handler`.

### `matchmaking.Service`

Fields: three repos, store, EventPublisher. Join/Leave orchestrate party rules + Redis + events.

### `matchmaking.Worker`

Fields: store, repos, bus, queue list, window, tick, MMRConfig, workerID, lease, log. `renewWhile` starts a goroutine.

### `queue.Store`

Holds `*redis.Client`, TTL, ten `*redis.Script`. Methods wrap Lua/HGETALL/ZRANGE.

### `notification.Hub`

RWMutex map of connections. `client{playerID, conn, send}`. `writePump` independent goroutine per connection.

### `repository.*Repo`

`pool *pgxpool.Pool`. CRUD via SQL.

### `config.Config`

All tunables. Value type returned by `Load`.

### Domain structs

`player.Player`, `match.Match`, `queue.Candidate`, `matchmaking.Unit`, `matchmaking.Assignment`, `matchmaking.Quality`, `notification.Event`.

---

# 19. Important Functions Explained

### `SelectPlayers(cands, n, cfg)` — `engine.go`

- **In:** candidates, n=10, MMRConfig with NowMs
- **Out:** n closest eligible or nil
- **Algo:** sort seeds by wait; for each seed compute rating/ping windows; filter; sort by `matchCost`; take n
- **Complexity:** O(S · C log C) worst-case S=C=window (~30) → fine
- **Side effects:** none

### `SelectUnits` / `packUnits`

Subset-sum DFS packing units to exact 10 without splitting parties. Exponential in number of units but window is small.

### `SnakeTeams`

Sort by rating desc. Assign teams `[1,2,2,1,1,2,2,1,1,2]` — classic 1-2-2-1 snake.

### `AssignPartyTeams` / `pickTeam`

Largest units first; place on team with room (≤5) preferring lower rating sum.

### `ComputeQuality`

`score = max(0, 1000 - ratingSpread - 2*teamDelta - latencySpread)`.

### `RatingWindow` / `LatencyWindow`

`base + (waitMs/expandEvery)*expandBy` capped.

### `Store.Claim`

Builds ARGV matchID, token, workerID, expireAt, ttl, playerIDs…. Lua returns 0/1.

### `Worker.processQueue`

Side effects: Redis claim, PG insert, commit, party status, pub/sub, logs.

### `pickFillers` (JS)

Sort idle same-region by band penalty + 10*|Δrating| + |Δping|. Slice to fill 10. **Side effect:** none; caller joins.

### `respondIdempotent`

Side effect: Redis SET idem key even for 4xx/5xx responses (stores whatever `next()` returned). Retries replay errors too.

---

# 20. Middleware Flow

**Only one HTTP middleware:** `withLog`.

```
request → withLog (start timer) → ServeMux route → handler → json write → withLog logs method, path, duration_ms
```

**Does not exist:** auth, CORS middleware (same origin), recovery/panic wrapper, request ID, rate limit, gzip, validation library (manual in handlers).

**WebSocket:** not middleware; handler upgrades then blocks on `ReadMessage`.

**Frontend:** no axios interceptors; `api()` throws `ApiError`.

---

# 21. Error Handling

### HTTP

Typed sentinel errors in `matchmaking` → status codes. Unknown errors → 500 `"internal error"` + slog.Error (message not leaked).

### Redis Lua

String results `OK`/`IDEMPOTENT`/`CONFLICT` parsed; unexpected → fmt.Errorf.

### Postgres

`pgx.ErrNoRows` → `repository.ErrNotFound`. Match insert rollback via `defer tx.Rollback`. Persist failure → `Release` claim; `errors.Join` if release also fails.

### Worker tick

Logs error, continues next tick unless ctx cancelled. Claim miss is not an error (info log).

### Frontend

Toast 4.2s. 409 on join while searching may mean already MATCHED — `useQueue` fetches match. Cancel leave ignores 409.

### Retries

WS reconnect exponential 800ms → 8s. No HTTP retry library. Worker retries claims next tick. **No** idempotent join from UI (`Idempotency-Key` unused by React).

---

# 22. Logging System

- Init: `slog.New(slog.NewTextHandler(os.Stdout, nil))` — default Info level, **not JSON**, **no source**.
- API: listen addr; each HTTP path+duration; WS upgrade errors; request failures.
- Worker: started (id, tick, lease, queue count); claim lost; persist/commit failures; match created with quality/ping; stopping.
- Hub: marshal errors; dropping ws event.
- Bus: subscribed; invalid payload.
- **No correlation IDs**, no traceparent, no player_id on every HTTP log (path only).
- Healthcheck polling will spam `http method=GET path=/healthz`.

---

# 23. Security Review

| Area | Status | Improvement |
|---|---|---|
| Authn | None | JWT/session bound to player_id |
| Authz | Party leader checks only | Cannot impersonate |
| JWT | N/A | |
| SQL injection | Parameterized `$1` | Keep; never concat |
| XSS | React default escaping; `JSON.parse` WS | Avoid `dangerouslySetInnerHTML` (not used) |
| CSRF | Same-site fetches, no cookies | If cookies added, need tokens |
| CORS | Unneeded on :3000; WS CheckOrigin true | Restrict origins |
| Secrets | Default password in example; Redis open | Compose secrets, Redis AUTH, SSL |
| Password hashing | N/A | |
| Body size | 1MB cap | Good |
| WS | Read limit 512; pong timeout 60s | Origin check |
| Idempotency key | Client-controlled Redis key prefix `idem:` | Bound key to player; compare-and-set to avoid two in-flight same key |
| Player_id in query | Guessable sequential UUIDs | Random IDs in prod |
| Frontend fill | Joins **other players** without consent | Demo-only; never do in production |
| Docker | API published 8080 to host | Fine for local; don’t expose without auth |
| Supply chain | `go mod tidy` in Docker | Pin modules; don’t tidy at build in CI |
| PII | Usernames only | |

---

# 24. Performance Analysis

### Bottlenecks

1. **`useRosterStatus`**: 25 HTTP status calls every 2s from every open lobby tab → O(tabs × 25) to API/Redis.
2. **`Candidates`**: sequential HGETALL per ZSET member.
3. **`packUnits` DFS**: OK at window 30, dangerous if window → thousands.
4. **Pub/sub**: all events to all API instances; Hub then filters recipients — extra unmarshal.
5. **Match Get**: join all players every MATCH_FOUND (fine at 10 rows).
6. **Logging every healthz**.
7. **No Redis pipelining** on candidate fetch.

### Expensive queries

`MatchRepo.Get` and `PartyRepo.Get` are small joins. No N+1 in SQL. No pagination (not needed).

### Memory

Hub buffers 16 events/client; Hub `outbound` unused. Worker holds one match in memory.

### Network

UI filler joins up to 9 extra POSTs. WS + 1s poll duplication while searching.

### Suggested optimizations

Pipeline HGETALL; replace roster polling with one `GET /roster/status` or WS `QUEUE_UPDATED`; structured logs sampled health; Lua that returns candidate hashes in one EVAL; raise candidate window only when queue is large.

---

# 25. Scalability Analysis

### Horizontal

| Component | Stateless? | Scale how |
|---|---|---|
| API | Almost (Hub is in-memory) | Scale API: **must** keep Redis pub/sub so MATCH_FOUND reaches the replica holding the socket. Sticky WS optional. |
| Worker | Stateless besides in-flight claim | Scale with `--scale worker`; Lua claim is the lock. |
| Redis | Single instance in compose | Bottleneck; Cluster would require hash-tag Lua keys. |
| Postgres | Primary | Reads could replica; writes are tiny. |
| nginx | Static | Scale with API via DNS/upstream (not configured). |

### 100x traffic thought experiment

- 25 players → 2500 concurrent queued: ZSET fine.
- 100x lobby tabs polling 25 statuses: API dies first — **must** stop fan-out poll.
- Worker 500ms tick × 2 queues: if many regions, list `QUEUES` grows; workers should **shard by region** (consistent hash worker_id → queue) to avoid wasted Select+failed claims.
- Claim contention: many workers on one region → thundering herd of failed claims; jitter or per-queue mutex (Redis SETNX) would help.
- Pub/sub payload to every API replica: switch to Redis Streams + consumer groups or NATS if events must be reliable.
- Postgres 100x matches/sec: still easy; 10 inserts/txn.
- Single Redis thread: Lua is the scalability ceiling.

### Load balancing

Only Docker published ports. No nginx upstream round-robin.

---

# 26. CI/CD Pipeline

**There is no CI/CD in this repository.**

- No `.github/workflows`
- No GitLab CI, Jenkinsfile, CircleCI
- No deploy scripts beyond Compose

**Test entry used locally:** `docker compose --profile test run --rm test` → `go test ./...` with `REDIS_ADDR=redis:6379`. Engine tests are pure; queue tests skip without Redis.

**Interview answer:** “V6 is local Compose. I would add a GitHub Action: `go test`, `golangci-lint`, docker build, and migrate dry-run.”

---

# 27. Testing Strategy

| Layer | Files | What |
|---|---|---|
| Unit | `internal/matchmaking/engine_test.go` | SelectPlayers, windows, snake, party packing, quality, ping clusters |
| Integration | `internal/queue/claim_test.go`, `return_test.go` | Live Redis DB 15: dual claim, expire, commit, idempotency JSON, return |
| HTTP | **none** | |
| Worker | **none** | |
| Frontend | **none** | |
| Migration | **none** | |

**Mocks:** none (interfaces unused in tests). `t.Skip` if Redis down.

**Coverage gaps:** joinMany party, HTTP svcStatus mapping, nginx, React fill, persist-fail release path, `SetStatusMany`, Hub drop-when-full.

`TestParseReturnResults` is a true unit test of Lua result parser.

---

# 28. Complete Feature Walkthroughs

### Agent select (UI only)

sessionStorage `bematch.me` → if MATCHED load match view; if QUEUED leave then lobby; if CLAIMED stay on lobby without overlay until MATCH_FOUND.

### Signup / Login / Payment

**Do not exist.**

### Party invite

`useParty` creates party on mount, disbands on unmount. FriendsPanel Invite → `AddPartyMember`. Same region + IDLE only in UI; API also checks OPEN and not already in a party.

### Find Match / matchmaking

Leader join → fill idle agents → worker → MATCH_FOUND. Overlay shows elapsed + queue_size from WS.

### Notification

WS events only. No email/push.

### Return to lobby

`POST /matchmaking/return` for **me** only. Roster still shows others MATCHED (locked cards).

### Kill-worker demo (README)

Queue 10, `docker kill` worker during CLAIMED; 5s later SweepExpired; surviving worker matches.

---

# 29. Sequence Diagrams

### Signup / Login

N/A — use Agent select (section 8 diagram).

### Join + match found

```mermaid
sequenceDiagram
  participant L as Leader UI
  participant F as Filler joins
  participant API as API
  participant Redis as Redis
  participant W as Worker
  participant PG as Postgres

  L->>API: POST join leader
  API->>Redis: joinMany party
  L->>API: POST join filler x N
  API->>Redis: join Lua
  loop every 500ms
    W->>Redis: ZRANGE candidates
    W->>W: SelectPlayers / SelectUnits
    W->>Redis: CLAIM 10
  end
  W->>PG: INSERT match
  W->>Redis: COMMIT MATCHED
  W->>Redis: PUBLISH MATCH_FOUND
  Redis->>API: subscribe
  API->>L: WS MATCH_FOUND
  L->>API: GET /matches/{id}
```

### Cache hit / miss

**Not applicable** as HTTP cache. Closest:

- **Status “hit”:** `HGETALL player_state` non-empty → QUEUED/CLAIMED/MATCHED
- **Status “miss”:** empty hash → IDLE (player still exists in SQL)

### Database write (match)

```mermaid
sequenceDiagram
  participant W as Worker
  participant TX as pgx Tx
  W->>TX: BEGIN
  W->>TX: INSERT matches
  loop 10 players
    W->>TX: INSERT match_players
  end
  W->>TX: COMMIT
```

### Queue processing / lease expire

```mermaid
sequenceDiagram
  participant W1 as Worker A
  participant W2 as Worker B
  participant R as Redis
  W1->>R: Claim token-a
  Note over W1: killed
  W2->>R: SweepExpired
  R->>R: expireLua → QUEUED
  W2->>R: Claim token-b OK
```

---

# 30. Interview Preparation

Questions are **only** about this repository. Model answers are short and accurate.

### Beginner (20)

**1. What does this repo do?**  
5v5 ranked matchmaking: queue in Redis, worker forms matches, Postgres stores them, React lobby.

**2. How do you start it?**  
`cp .env.example .env` optional; `docker compose up --build`. UI `:3000`, API `:8080`.

**3. Why two Go binaries?**  
API serves HTTP/WS; worker loops matching. Same image, different `command`.

**4. Where is player data stored?**  
Profiles in Postgres `players`; live queue state in Redis.

**5. What is a seed player?**  
One of 25 UUID rows inserted by migrations, shown as agent names in the UI.

**6. What regions exist?**  
`na` and `eu`. Separate queues `ranked_5v5:na` and `ranked_5v5:eu`.

**7. How does the UI talk to the API in Docker?**  
Browser hits nginx `:3000`; nginx `proxy_pass` to `api:8080`.

**8. What is `/healthz` for?**  
Docker liveness. Returns `{"status":"ok"}` without checking Redis/DB.

**9. What HTTP method joins the queue?**  
`POST /matchmaking/join` with player_id, game_mode, region.

**10. What does MATCH_FOUND mean?**  
WebSocket event after Postgres insert and Redis commit to MATCHED.

**11. Can you leave while CLAIMED?**  
No. Lua returns CONFLICT. Wait for commit or lease expiry.

**12. What is a party?**  
Up to 5 players; leader join queues everyone; they stay on one team.

**13. Which database driver?**  
pgx v5.

**14. Which Redis client?**  
go-redis v9.

**15. Is there Kubernetes?**  
No.

**16. Is there Kafka?**  
No. Redis pub/sub.

**17. How are teams built for solos?**  
Snake draft by rating.

**18. How do you run tests?**  
`make test` or compose profile `test`.

**19. What happens if you restart Redis?**  
Queues and MATCHED hot state vanish; Postgres matches remain.

**20. Why deterministic UUIDs?**  
Easy curl demos (`...0001` … `...0025`).

### Intermediate (30)

**1. Explain IDLE → MATCHED.**  
Join Lua QUEUED; worker Claim CLAIMED; Commit MATCHED. Leave from QUEUED; return from MATCHED.

**2. Why Lua?**  
Atomic multi-key updates so two workers cannot split a ten-pack.

**3. What does IDEMPOTENT mean in join Lua?**  
Already QUEUED for same mode+region; no duplicate ZADD.

**4. How is HTTP Idempotency-Key different?**  
Stores full JSON response 10 minutes; same key different player/op → 409.

**5. Why PERSIST on CLAIMED/MATCHED state?**  
So queue TTL doesn’t expire a player mid-match.

**6. Explain claim lease.**  
`claims:expiring` score = expireAt; SweepExpired runs expireLua; players return QUEUED.

**7. Why renew at lease/2?**  
Keep claim alive during slow Postgres write.

**8. What if Postgres insert fails after claim?**  
Worker `Release` Lua requeues; MATCH_FOUND not sent.

**9. Why candidate window 30 not whole queue?**  
Bound CPU of packing; oldest 30 by join time.

**10. Expanding MMR window formula?**  
`min(max, base + floor(wait/every)*by)`.

**11. Why latency weight 2?**  
Ping difference costs twice rating difference in `matchCost`.

**12. How are parties packed?**  
GroupUnits → SelectUnits DFS to sum sizes = 10.

**13. Why skip parties size > 5?**  
A team has 5 slots; cannot keep a 6-stack together.

**14. How does Hub not block Dispatch?**  
Non-blocking send; drop if buffer full.

**15. Why pub/sub instead of in-process channel only?**  
Worker and API are different processes (and future many APIs).

**16. Why CheckOrigin true?**  
Demo convenience; insecure if API is public.

**17. Party member join?**  
`ErrMemberCannotJoin` — only leader.

**18. Disband while queued?**  
LeaveMany then DISBANDED.

**19. Why GetMatch uses ErrPlayerNotFound?**  
Implementation quirk; HTTP still 404 not found.

**20. Frontend pickFillers — backend feature?**  
No. Client enqueues other seed agents so 10 exist.

**21. Why sessionStorage not localStorage?**  
Tab-scoped agent choice.

**22. Worker ID source?**  
WORKER_ID env, else HOSTNAME, else os.Hostname, else `"worker"`.

**23. Why no container_name on worker?**  
Compose scale requires unique names.

**24. migrate restart policy on-failure?**  
Retry if postgres flickered; should exit 0 when up to date.

**25. go mod tidy in Dockerfile?**  
Ensures modules; slower/less reproducible than `go mod download` with frozen sum.

**26. Status overlay of party_id from SQL?**  
If Redis party_id empty, ActiveByPlayer fills it for OPEN parties.

**27. WS read loop ignores payloads?**  
Server doesn’t need client messages; reads detect disconnect.

**28. Quality score can be 0?**  
Clamped if spread/delta/ping huge.

**29. High ping NA players?**  
player11–15 ~150–178ms; matcher prefers low-ping cluster until window expands.

**30. Why DB 15 in tests?**  
Avoid clobbering demo DB 0 in the same Redis.

### Senior (30)

**1. Why not Postgres SKIP LOCKED as the queue?**  
Need sorted-by-time + Lua multi-player invariant + pub/sub; SKIP LOCKED is for job queues of tasks not people with MMR windows.

**2. Is CLAIMED a user-facing state?**  
Briefly yes via status poll; UI treats it as searching; cannot leave/return.

**3. Dual-write Redis then Postgres?**  
Claim Redis first (reservation), persist, commit. Opposite order could persist matches for players who left. Failure path: Release.

**4. Could commit succeed and MATCH_FOUND fail?**  
Yes. Clients poll status — documented fallback. Event is best-effort.

**5. Pub/sub lost messages?**  
If API restart mid-publish, client relies on GET status.

**6. Split-brain two workers same ten?**  
Prevented: claim Lua requires all QUEUED and ZSCORE present; second returns 0.

**7. Stale claim after clock jump?**  
expireAt is worker’s Unix ms; Redis uses that score not Redis TIME in claim (Sweep uses worker now). Clock skew between workers can expire early/late.

**8. Requeue Lua vs expire Lua?**  
`Requeue` in store.go is for MATCHED/CLAIMED → QUEUED (odd condition); worker uses Release/Expire instead. Dead-ish API.

**9. Hash vs JSON in Redis?**  
Hashes allow HGET status without decode; Lua-friendly.

**10. Why not Redis Streams for events?**  
README: V6 stays pub/sub. Streams would give replay for late subscribers.

**11. Horizontal API + WS?**  
Must subscribe all APIs to the channel; Dispatch is local. No Redis adapter for gorilla.

**12. Idempotency race two parallel first requests?**  
Both miss GET, both run Join, both SET — last write wins; Lua join still single-queues. Fingerprint stored may not match the other request if they differed — edge case.

**13. Party ActiveByPlayer LIMIT 1 without FOR UPDATE?**  
Concurrent invite/create races possible.

**14. Disbanded party GET 404?**  
Members deleted; Get join returns no rows.

**15. Match history vs live MATCHED?**  
SQL keeps matches forever; Redis MATCHED is occupancy lock for demo.

**16. Return doesn’t alter SQL**  
Correct for “leave post-game screen”; match remains historically.

**17. Engine fairness: oldest seed first**  
Oldest player’s window used; they shouldn’t wait forever while a tight cluster of newcomers matches without them — actually newcomers can match around them if a later seed in the sorted list… seeds are oldest-first, first success wins, so oldest gets first chance to form a match. Good.

**18. Snake vs party assign**  
Snake would split a party; hence branch on HasParty.

**19. DFS packUnits not optimal MMR**  
First feasible pack after greedy sort by cost to seed — not global optimum. Interview: “good enough at N=30.”

**20. CANDIDATE_WINDOW vs MatchSize**  
Worker bumps window to at least 10.

**21. Frontend filler bypasses party**  
Fillers join as solos; may land on the opposite team. Party of 3 + 7 fillers: party together, fillers assigned by pickTeam.

**22. Security of filler joins**  
Impersonation: UI can queue any idle UUID. By design for demo.

**23. Observability gap**  
No metrics for claim fail rate, queue depth, match quality histograms.

**24. Health vs ready**  
healthz true while Redis down; worker/API would error on use. Compose only waits API health not Redis from frontend POV (frontend depends on API).

**25. nginx /parties without slash**  
Prefix match works for `/parties/uuid/members`.

**26. gzip off**  
Tiny JSON; WebSocket shouldn’t be gzipped by this server block anyway.

**27. Why alpine wget not curl?**  
Smaller; Dockerfile installs wget for healthcheck.

**28. Shared module internal/**  
API and worker compile different mains but one matching algorithm — single source of truth.

**29. Config on API unused MMR fields**  
Same Load() for simplicity.

**30. Test skip vs fail CI**  
Without Redis, claim tests skip — CI must provide Redis or false green.

### Staff Engineer (20)

**1. If you had to productionize this in 90 days, what is the architecture?**  
Auth gateway; Redis Cluster with hash tags `{queue:na}`; workers sharded by region; API replicas + sticky or shared WS (or gateway); Postgres matches; Streams/NATS for events; metrics; remove client-side filler — real population; anti-cheat rate limits; dedicated ready endpoint.

**2. Why is the filler in the client a design smell?**  
Matchmaker should not depend on one browser to enqueue bots. It couples UX to pool size and is an abuse vector.

**3. How would you shard matchmaking?**  
One queue key per mode:region:skill_bucket; workers subscribe to a subset; cross-bucket expand as wait grows.

**4. Compare lease-claim vs Redis lock around whole Select.**  
Lock serializes a region (simple, lower throughput). Lease-claim allows parallel select then optimistic claim (this repo). Choose based on conflict rate.

**5. What is the CAP posture?**  
Redis is AP for hot state (lost on restart). Postgres CP for history. Explicit: “Redis restart drops queues by design.”

**6. How do you prevent MMR inflation / smurfs?**  
Not in repo. Would live in player service, not the matcher.

**7. Game server allocation missing — where does it fit?**  
After commit, publish to an allocator; status ALLOCATING; `SERVER_READY` (called out as not in V6). Don’t hold CLAIMED during allocate — use MATCHED + separate reservation.

**8. Multi-region active-active Redis?**  
Lua atomicity is single-slot. Cross-region Redis is a footgun; pin a queue to one Redis.

**9. How to make MATCH_FOUND reliable?**  
Write event to `outbox` table in the same Postgres TX as match insert; relay to Streams; WS consumers idempotent by match_id.

**10. Backpressure when Hub drops events?**  
Increase buffer, or fall back to “client must poll” (already), or per-player Redis list.

**11. Cost model at 1M DAU**  
CPU: packing; Redis: QPS on join/status; biggest waste today: 25× poll. Fix protocol first, then scale Redis.

**12. Why not microservices for party vs match vs player?**  
Three tables and 25 users. Split when teams/deployments independently fail. Current modular monolith in `internal/` is correct.

**13. Failure domain of nginx?**  
If frontend dies, curl API still works. If API dies, nginx 502; worker still matches but nobody gets WS (poll would fail too).

**14. Schema evolution of quality columns**  
Additive migrations with defaults — good. Down migrations data-lossy on seed reshape.

**15. How would you A/B test snake vs optimization matcher?**  
`MATCH_ALGO` env per worker subset; persist `algo_version` on matches; compare quality_score and wait time.

**16. Legal/ToS of queuing other users**  
Demo only. Production: consent, TOS, and never let a client drive another user’s matchmaking.

**17. What does “atomic CLAIMED lease” buy vs SETNX lock?**  
Lock: one worker per region. Lease: reservation of exact player set with fencing token; other workers can match disjoint sets in the same ZSET.

**18. Observing stuck CLAIMED**  
If SweepExpired broken, players 409 forever. Alert on `HGET status=CLAIMED` older than 2 leases.

**19. Should queue_entry survive MATCHED?**  
Currently deleted. Status still has match_id on player_state. GET match hits Postgres. Fine.

**20. Biggest architectural lie in the UI?**  
Cinematic “live pool fills remaining seats” hides that **this tab** is the filler orchestrator, not the worker.

---

# 31. Explain Like I'm in an Interview

### Overall system

- **30s:** Docker Compose 5v5 matcher. Redis queue, Go worker, Postgres matches, React lobby behind nginx.
- **2m:** Players JOIN a ZSET per region. Worker every 500ms takes oldest 30, expands MMR/ping windows with wait, packs parties, Lua-claims 10 with a 5s lease, writes SQL, commits MATCHED, pub/sub MATCH_FOUND. Two workers can’t commit the same 10. UI proxies via nginx and auto-fills seed agents so a match can form.
- **5m:** Walk state machine, Lua all-or-nothing, lease expiry demo, snake vs party assignment, quality formula, why pub/sub, why no Kafka, polling fallback, security hole of no auth and client fillers, how you’d shard.

### Redis Lua queue

- **30s:** All state transitions are Lua so they’re atomic.
- **2m:** Keys: queue ZSET, player_state, queue_entry, claim hash, claims:expiring. Join/leave/claim/commit/release/expire scripts.
- **5m:** Trace Claim ARGV, token fencing, PERSIST, SweepExpired, idempotent join vs HTTP idem key.

### Matching engine

- **30s:** Expanding windows + cost = rating gap + 2×ping gap; snake or party pack.
- **2m:** Oldest seed first; eligible within windows; closest n. Parties are units; DFS fills 10; same team.
- **5m:** Tests for split MMR bands, ping clusters, party >5 skipped, quality 1000-spread-2Δ-latSpread.

### Worker leases

- **30s:** CLAIMED is a lock with TTL; crash → requeue.
- **2m:** Scale workers; first claim wins; renew during persist; Release on SQL fail.
- **5m:** Kill-worker README demo; compare to Redlock; clock skew; why token on commit.

### Frontend

- **30s:** Vite React, three screens: select, lobby, match found.
- **2m:** useParty auto-create, useQueue fill+WS+poll, useRosterStatus 2s, sessionStorage agent.
- **5m:** nginx locations, filler algorithm, locked cards, return-only-me.

### Postgres

- **30s:** players, matches, match_players, parties, party_members.
- **2m:** migrations v1–v4 reshape NA/EU ping; tx insert match; no ORM.
- **5m:** ER, indexes, app-enforced one active party, disband 404.

### Nginx / Docker

- **30s:** frontend image builds SPA, nginx serves and proxies.
- **2m:** Compose health order, one backend Dockerfile two commands, worker scale.
- **5m:** layer cache, .dockerignore, no TLS, no k8s.

---

# 32. Hidden Gems

1. **All-or-nothing claim Lua** — interview gold for “how do you lock 10 players?”
2. **Fencing token** (`claim_token`) on commit/renew/release.
3. **Lease + SweepExpired** crash safety without Kafka transactions.
4. **Expanding dual windows** (MMR and ping) with tests that prove “wait then match.”
5. **Party-as-unit packing** instead of breaking stacks.
6. **Snake order array** explicit and testable.
7. **HTTP method+path ServeMux** (Go 1.22) — no extra router.
8. **BOM strip** in `decodeJSON` — Windows curl/PowerShell friendliness (README even documents PowerShell body issues).
9. **Idempotency-Key replay of raw JSON** including status code.
10. **Same image, two commands** — ops simplicity.
11. **WS + poll dual path** — production-grade client resilience.
12. **`pickFillers` band penalty 10000** — keeps 25ms cluster from mixing 150ms until necessary.
13. **Quality persisted** — you can query fairness later.
14. **`Event.Recipients()` dedupe** — QUEUE_UPDATED lists all queued IDs so everyone in that region gets the size update… **wait**: Recipients is PlayerID + PlayerIDs. QUEUE_UPDATED sets PlayerIDs to **everyone currently queued**, so Hub sends the event to all queued players’ sockets. Clever regional broadcast without a “room” abstraction.
15. **Party GET orders leader first** (`CASE WHEN pm.player_id = p.leader_id THEN 0`).
16. **Claim key PEXPIREAT + 60s slack** vs ZSET expire score — claim hash outlives lease so expireLua can still read `players` list.

### Underrated / leftover

- `Hub.outbound` unused
- `Store.Requeue` unused by worker
- `PartyRepo.SetStatusMany` unused
- `ws_session` never read
- `Event.Position` field unused
- `party.Contains` unused

These are good “I read the code” talking points.

---

# 33. Improvement Roadmap

### Quick wins

- Ready probe: ping Redis + Postgres
- Don’t log `/healthz` at Info
- Pipeline candidate HGETALLs
- Restrict WebSocket origin
- Fix `GetMatch` not-found error type
- Batch roster status API
- Use `SetStatusMany` in worker
- Remove dead Hub.outbound / document Requeue

### Medium

- HTTP tests with `httptest` + miniredis
- Request ID middleware
- JSON slog + match_id fields
- Redis AUTH
- Unique partial index one active party per player
- Idempotency SETNX lock
- Worker jitter on claim fail
- Stop UI filler; add a `dev fill` API instead

### Large refactors

- Outbox for MATCH_FOUND
- Region-sharded workers
- Real auth
- Game server lifecycle
- OpenAPI generated clients
- Extract matching engine as a library with sim harness (10k fake players)

### Production readiness

- CI (test, lint, vuln scan)
- TLS, secrets manager
- Metrics: queue depth, wait p50/p99, claim fail, quality
- Alerts on stuck CLAIMED
- Backups for Postgres
- Redis persistence policy explicit (today: none)
- Rate limits per IP
- Load test Compose + k6
- Kubernetes manifests **after** the app is 12-factor (readiness, no in-memory-only correctness)

---

# 34. Complete Dependency Graph

### Go module packages

```mermaid
flowchart TB
  cmdAPI[cmd/api]
  cmdW[cmd/worker]
  http[internal/http]
  mm[internal/matchmaking]
  cfg[internal/config]
  q[internal/queue]
  n[internal/notification]
  repo[internal/repository]
  p[internal/player]
  m[internal/match]
  pty[internal/party]

  cmdAPI --> cfg
  cmdAPI --> http
  cmdAPI --> mm
  cmdAPI --> n
  cmdAPI --> q
  cmdAPI --> repo
  cmdW --> cfg
  cmdW --> mm
  cmdW --> n
  cmdW --> q
  cmdW --> repo
  http --> mm
  http --> n
  http --> q
  http --> pty
  http --> repo
  mm --> q
  mm --> n
  mm --> repo
  mm --> p
  mm --> m
  mm --> pty
  mm --> cfg
  repo --> p
  repo --> m
  repo --> pty
  q --> redis[go-redis]
  repo --> pgx[pgx]
  http --> ws[gorilla/websocket]
  http --> uuid[google/uuid]
```

### Compose services

```mermaid
flowchart LR
  FE[frontend] --> API[api]
  API --> PG[postgres]
  API --> RD[redis]
  WK[worker] --> PG
  WK[worker] --> RD
  MIG[migrations] --> PG
  TEST[test profile] --> RD
```

### npm

`react`, `react-dom`, `@fontsource/*`, Vite, `@vitejs/plugin-react`. No Redux, no router package (view state in `App.jsx`).

### Folder dependencies (frontend)

`App` → views, hooks, api, roster  
hooks → api, fill, roster, ws  
views → components, roster  
components → roster  

---

# 35. Startup and Shutdown Lifecycle

## `docker compose up`

1. Compose parses YAML, interpolates `${VAR:-default}` from `.env` if present.
2. Builds `bematch-backend:local` (api+worker), frontend, migrations if needed.
3. Creates `matchmaking-net` and `postgres_data`.
4. Starts **postgres** and **redis** in parallel.
5. Postgres init: user/db from env; volume empty → cluster init.
6. Health: `pg_isready`, `redis-cli ping`, every 5s, 10 retries.
7. **migrations** runs `migrate up`. Applies 000001–000004 if schema_migrations empty. Container exits 0. `restart: on-failure` if it crashed.
8. **api** starts `/app/api`: Load config, pgx pool ping (fails if migrate incomplete — depends_on prevents that), Redis ping, Hub.Run, Bus.Subscribe, ListenAndServe `:8080`. Health wget `/healthz`.
9. **worker** starts `/app/worker`: same stores, ticker loop, SweepExpired immediately then every tick.
10. **frontend** waits for API healthy, nginx listens 80 mapped to host 3000.

First match possible once 10 players are QUEUED in one region.

## Graceful shutdown `docker compose down`

1. SIGTERM to containers (Compose stop timeout default 10s).
2. API: signal context cancel → `Shutdown` 10s → stop new HTTP; in-flight finish; pool/redis close. WS connections closed as process dies.
3. Worker: ctx cancel → “worker stopping”; mid-claim: renew stops; lease may expire after down if Redis still up… but Redis is also stopping — **claims may be lost** with Redis (no volume). Postgres volume keeps matches.
4. `down -v` deletes `postgres_data` — **destroys matches and players** until migrate runs again.

## `docker compose restart redis`

Drops all queues, MATCHED locks, idem keys, presence. UI: locked cards unlock after status poll sees IDLE. SQL matches still GET-able by ID.

---

# 36. End-to-End Data Flow

Concrete story: **VEX (player01) invites NYX, clicks Find Match.**

1. **User** selects VEX. `sessionStorage` set. `POST /parties` `{leader_id: ...0001}` → SQL parties OPEN + member leader.
2. **Invite** NYX: `POST /parties/{id}/members` `{player_id: ...0002}` if NYX IDLE same region.
3. **Find Match:** `POST /matchmaking/join` VEX. Service loads both members’ rating/latency from SQL, `joinManyLua`: both `player_state` QUEUED, ZADD both with same timestamp, `party_id` set, party status QUEUED. Publish QUEUE_JOINED ×2 and QUEUE_UPDATED.
4. **Fill:** `refresh` 25 statuses; `pickFillers` wants 8 more NA idle low-ping near 800–860. Joins player03–10 typically. Each join Lua OK. Queue size 10.
5. **Worker tick:** size≥10; ZRANGE 30; all solos+party units; HasParty true; pack 3+1×7; AssignPartyTeams (stack of 2 on team 1); quality computed; `uuid` match+token; **Claim** 10 → CLAIMED; renew goroutine; **INSERT** matches + 10 match_players; **Commit** MATCHED; parties MATCHED; **PUBLISH** MATCH_FOUND with teams.
6. **Bus** on API unmarshals; Hub writes JSON to VEX (and every player_id in the event, including fillers if their sockets exist — fillers have no UI).
7. **useQueue** `matches.get`; MatchFound view quality/ping.
8. **Return:** `POST /matchmaking/return` VEX only → Redis DEL VEX state; NYX still MATCHED; Postgres unchanged.
9. **Response path to user:** JSON 200s for each HTTP call; cinematic board from GET match.

```mermaid
flowchart TD
  A[Click Find Match] --> B[Validate JSON UUID]
  B --> C[Load players SQL]
  C --> D[Party rules]
  D --> E[Lua join ZSET + HASH]
  E --> F[PUBLISH queue events]
  F --> G[UI joins fillers]
  G --> H[Worker select 10]
  H --> I[Lua CLAIM lease]
  I --> J[SQL match TX]
  J --> K[Lua COMMIT MATCHED]
  K --> L[PUBLISH MATCH_FOUND]
  L --> M[WS + GET /matches]
  M --> N[MATCH FOUND UI]
```

---

## Appendix A — State machine cheat sheet

| From | Event | To |
|---|---|---|
| (none) | join | QUEUED |
| QUEUED | join same mode/region | QUEUED (idempotent) |
| QUEUED | leave | IDLE |
| QUEUED | claim | CLAIMED |
| CLAIMED | commit | MATCHED |
| CLAIMED | release/expire | QUEUED |
| MATCHED | return | IDLE |
| CLAIMED | join/leave/return | CONFLICT |
| MATCHED | join/leave | CONFLICT |

## Appendix B — Components explicitly absent

Kubernetes, Terraform, Helm, GitHub Actions, Kafka, RabbitMQ, Redis Streams, JWT, OAuth, OpenAPI spec, gRPC, Prometheus, Grafana, Elasticsearch, email, Stripe, game servers, rate limiting, CSRF tokens, TLS certificates, Prisma, Spring, FastAPI, MongoDB, MySQL.

## Appendix C — File index for last-minute revision

| Concern | File |
|---|---|
| Routes | `internal/http/server.go` |
| WS | `internal/http/ws.go` |
| Join rules | `internal/matchmaking/service.go` |
| MMR/teams | `internal/matchmaking/engine.go` |
| Tick/claim | `internal/matchmaking/worker.go` |
| Lua | `internal/queue/scripts.go` |
| Redis API | `internal/queue/store.go` |
| Idempotency | `internal/queue/idem.go`, `respondIdempotent` |
| Events | `internal/notification/*.go` |
| SQL | `internal/repository/*.go`, `migrations/` |
| Compose | `docker-compose.yml` |
| nginx | `docker/frontend/nginx.conf` |
| UI fill | `web/src/lib/fill.js`, `web/src/hooks/useQueue.js` |
| Contract | `docs/api.md` |

---

*End of handbook. If you can explain Lua claim, expanding windows, party packing, and why MATCH_FOUND is after commit, you can defend this architecture in a staff-level interview.*
