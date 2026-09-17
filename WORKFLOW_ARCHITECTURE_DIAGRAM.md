# BEMATCHSERVICE — Workflow Architecture Diagram

**Version:** V10 (Kubernetes, observability, outbox/stream events, game-server allocator, match lifecycle sim)  
**Purpose:** End-to-end workflow and component interaction reference for the entire application.

---

## 1. System Context

```mermaid
flowchart TB
  subgraph client [Client Layer]
    Browser[React Lobby UI<br/>:3000]
  end

  subgraph edge [Edge Layer]
    NGINX[nginx<br/>static SPA + reverse proxy]
  end

  subgraph app [Application Layer]
    API[Go API<br/>:8080<br/>REST + WebSocket]
    Worker[Go Worker<br/>N replicas<br/>match loop + lifecycle tick]
    Allocator[Go Allocator<br/>:8081<br/>game server pool]
  end

  subgraph data [Data Layer]
    Redis[(Redis 7<br/>queue · state · stream)]
    PG[(PostgreSQL 16<br/>players · parties · matches · outbox)]
  end

  subgraph obs [Observability]
    Prom[Prometheus :9091]
    Graf[Grafana :3001]
    Jaeger[Jaeger :16686]
  end

  Browser -->|HTTP + WS same origin| NGINX
  NGINX -->|/matchmaking, /ws, /players, /matches| API
  NGINX -->|static dist| Browser

  API -->|pgx pool| PG
  API -->|Lua scripts + XREAD stream| Redis
  Worker -->|claim/commit Lua| Redis
  Worker -->|INSERT match + outbox| PG
  Worker -->|POST /allocate| Allocator
  Allocator -->|game_servers table| PG

  API -.->|OTLP traces| Jaeger
  Worker -.->|OTLP traces| Jaeger
  Allocator -.->|OTLP traces| Jaeger
  API -->|/metrics| Prom
  Worker -->|/metrics :9090| Prom
  Prom --> Graf
```

### Process map

| Process | Binary | Responsibility |
|---------|--------|----------------|
| **API** | `cmd/api` | HTTP routes, WebSocket hub, join/leave/party/accept, outbox relay |
| **Worker** | `cmd/worker` | 500 ms tick: sweep claims, match 10 players, persist, allocate, lifecycle |
| **Allocator** | `cmd/allocator` | Simulated game-server pool: allocate / release |
| **Frontend** | nginx + Vite build | Agent select, lobby, queue overlay, match-found screen |

API and Worker **never call each other directly**. They coordinate through **Redis** (queue state, events stream) and **PostgreSQL** (durable matches, outbox).

---

## 2. Deployment Topology

### Docker Compose (local / demo)

```mermaid
flowchart LR
  subgraph startup [Startup Order]
    PG[(postgres)] --> MIG[migrations<br/>one-shot up]
    MIG --> ALLOC[allocator]
    MIG --> API[api]
    MIG --> W[worker x N]
    ALLOC --> API
    API --> FE[frontend]
    API --> PROM[prometheus]
    PROM --> GRAF[grafana]
  end
```

| Service | Port | Notes |
|---------|------|-------|
| `frontend` | 3000 | nginx proxies API + WS |
| `api` | 8080 | healthz, readyz, metrics |
| `allocator` | 8081 (internal) | `ALLOC_FAIL_RATE` for failure demo |
| `worker` | 9090 (internal) | `--scale worker=2` supported |
| `prometheus` | 9091 | scrapes api + workers via Docker SD |
| `grafana` | 3001 | pre-provisioned matchmaking dashboard |
| `jaeger` | 16686 | OTLP on 4318 |

### Kubernetes (production-shaped)

```mermaid
flowchart TB
  subgraph k8s [Kubernetes Cluster]
    NS[namespace + ConfigMap + Secrets]
    DATA[Postgres + Redis StatefulSets]
    APP[API Deployment + Allocator Deployment]
    WRK[Worker Deployment<br/>replicas configurable]
    OBS[Prometheus + Grafana]
  end
  NS --> DATA --> APP
  DATA --> WRK
  APP --> OBS
```

Manifests live under `deploy/k8s/` (Kustomize: namespace, data, app, workers, observability).

---

## 3. End-to-End Player Workflow

```mermaid
flowchart TD
  A[Open lobby :3000] --> B[Select agent<br/>sessionStorage]
  B --> C[Create party<br/>POST /parties]
  C --> D{Invite friends?}
  D -->|yes| E[POST /parties/:id/members<br/>max 5, same region]
  D -->|no| F[Find Match]
  E --> F

  F --> G[Leader POST /matchmaking/join<br/>queues whole party]
  G --> H[Client silently joins filler agents<br/>until 10 in region]
  H --> I[WebSocket + 1s status poll<br/>QUEUE_JOINED / QUEUE_UPDATED]

  I --> J[Worker forms match<br/>claim → persist → commit]
  J --> K[MATCH_FOUND event<br/>UI shows teams]

  K --> L[Worker calls Allocator<br/>SERVER_ALLOCATING → READY]
  L --> M[SERVER_READY event<br/>connection token + host]

  M --> N{All 10 accept<br/>within deadline?}
  N -->|yes| O[IN_GAME sim window]
  N -->|no| P[MATCH_CANCELLED<br/>REQUEUED → back to queue]

  O --> Q[MATCH_COMPLETED<br/>ratings ±25]
  Q --> R[Return to lobby<br/>POST /matchmaking/return<br/>releases self to IDLE]
```

**Region rule:** NA (`player01`–`player15`) and EU (`player16`–`player25`) never share a queue or match.

---

## 4. HTTP + WebSocket Request Path

```mermaid
sequenceDiagram
  participant B as Browser
  participant N as nginx :3000
  participant A as API :8080
  participant R as Redis
  participant D as PostgreSQL
  participant H as WS Hub

  B->>N: GET / (SPA)
  N-->>B: index.html + assets

  B->>N: WS /ws/matchmaking?player_id=
  N->>A: proxy Upgrade
  A->>H: register connection
  A->>R: SET presence key

  B->>N: POST /matchmaking/join
  N->>A: proxy
  A->>D: load player + party
  A->>R: join.lua / joinMany.lua
  A->>R: XADD matchmaking:events
  Note over A,R: QUEUE_JOINED per member

  A-->>B: 200 QUEUED

  Note over A,H: Bus XREAD loop
  R-->>A: stream message
  A->>H: dispatch to player sockets
  H-->>B: MATCH_FOUND / SERVER_READY / ...
```

### API surface (workflow-relevant)

| Method | Path | Workflow role |
|--------|------|---------------|
| `POST` | `/matchmaking/join` | Enqueue player or party |
| `POST` | `/matchmaking/leave` | Dequeue (leader dequeues party) |
| `POST` | `/matchmaking/return` | `MATCHED` → `IDLE` for one player |
| `GET` | `/matchmaking/status` | Poll fallback; source of truth |
| `GET` | `/ws/matchmaking` | Push: queue + match events |
| `POST` | `/matches/:id/accept` | Ready check during `READY` |
| `POST` | `/matches/:id/cancel` | Cancel + requeue all 10 |
| `POST` | `/matches/:id/complete` | Manual complete (sim uses worker tick) |
| `POST` | `/parties` | Create party on agent select |
| `GET` | `/readyz` | Redis + Postgres readiness |
| `GET` | `/metrics` | Prometheus scrape target |

---

## 5. Matchmaking Worker Loop

Runs every **500 ms** (`WORKER_TICK_MS`). Multiple workers compete; Lua claims are all-or-nothing.

```mermaid
flowchart TD
  START([tickOnce]) --> SWEEP[Sweep expired CLAIMED leases<br/>→ requeue to QUEUED]
  SWEEP --> LIFE[Lifecycle.Tick<br/>accept timeouts · start game · auto-complete]
  LIFE --> LOOP{For each queue<br/>ranked_5v5:na / :eu}

  LOOP --> SIZE{queue size ≥ 10?}
  SIZE -->|no| LOOP
  SIZE -->|yes| CAND[ZRANGE oldest N candidates<br/>CANDIDATE_WINDOW=30]

  CAND --> PACK{Has party units?}
  PACK -->|yes| PT[SelectUnits + AssignPartyTeams<br/>parties stay on same team]
  PACK -->|no| ST[SelectPlayers + SnakeTeams<br/>expanding MMR + ping windows]

  PT --> QUAL[ComputeQuality score]
  ST --> QUAL

  QUAL --> CLAIM[Lua Claim: 10 × CLAIMED<br/>5s lease + claim token]
  CLAIM -->|lost race| LOOP
  CLAIM -->|ok| RENEW[Background lease renew]

  RENEW --> PERSIST[Postgres INSERT match<br/>+ match_players + outbox row]
  PERSIST -->|fail| RELEASE[Lua Release claim]
  PERSIST -->|ok| COMMIT[Lua Commit → MATCHED]

  COMMIT --> ALLOC[Lifecycle.Allocate<br/>POST allocator /allocate]
  ALLOC -->|fail| CANCEL[CancelMatch + requeue]
  ALLOC -->|ok| READY[Set READY + accept deadline<br/>outbox SERVER_READY]

  READY --> LOOP
```

### Expanding match windows

| Dimension | Base | Expand every | Expand by | Max |
|-----------|------|--------------|-----------|-----|
| MMR | 300 | 5 s | 50 | 2000 |
| Latency (ms) | 50 | 5 s | 50 | 400 |

Ping comes from `players.latency_ms` in Postgres, not the join request body.

---

## 6. Dual State Machines

### 6.1 Redis player occupancy (hot path)

```mermaid
stateDiagram-v2
  [*] --> IDLE: player exists
  IDLE --> QUEUED: POST /matchmaking/join
  QUEUED --> IDLE: POST /matchmaking/leave
  QUEUED --> CLAIMED: worker Lua claim (lease)
  CLAIMED --> QUEUED: lease expires / Release
  CLAIMED --> MATCHED: worker Lua commit
  MATCHED --> IDLE: POST /matchmaking/return (self only)
  MATCHED --> QUEUED: match cancelled / requeued
```

**Conflict rules:** join/leave return **409** while `CLAIMED` or `MATCHED` (except return for matched self).

### 6.2 PostgreSQL match status (durable lifecycle)

```mermaid
stateDiagram-v2
  [*] --> MATCHED: worker Create
  MATCHED --> SERVER_ALLOCATING: Lifecycle.Allocate
  SERVER_ALLOCATING --> READY: server assigned + accept deadline
  SERVER_ALLOCATING --> CANCELLED: alloc failure
  READY --> IN_GAME: all 10 accepted OR deadline + all accepted
  READY --> CANCELLED: accept timeout / player cancel
  IN_GAME --> COMPLETED: sim duration elapsed (worker tick)
  CANCELLED --> [*]: players requeued in Redis
  COMPLETED --> [*]: ratings updated ±25
```

---

## 7. Event Delivery Pipeline

V8+ uses a **transactional outbox** for match lifecycle events and **Redis Streams** (not pub/sub) for fan-out to all API replicas.

```mermaid
flowchart LR
  subgraph writers [Event Writers]
    API_JOIN[API: join/leave]
    WORKER[Worker / Lifecycle]
  end

  subgraph durable [Durable]
    OB[(outbox table<br/>same TX as match write)]
    PG_MATCH[(matches)]
  end

  subgraph stream [Redis Stream]
    XS[matchmaking:events<br/>XADD max ~10k]
  end

  subgraph delivery [API Process]
    RELAY[RelayOutbox<br/>200ms poll]
    XREAD[Bus.Subscribe<br/>XREAD block]
    HUB[WebSocket Hub<br/>per-player fan-out]
  end

  API_JOIN -->|direct XADD| XS
  WORKER --> PG_MATCH
  WORKER --> OB
  RELAY --> OB
  RELAY -->|publish + mark sent| XS
  XREAD --> XS
  XREAD --> HUB
  HUB --> WS[Connected clients]
```

### Event types

| Type | When emitted | Recipients |
|------|--------------|------------|
| `QUEUE_JOINED` | After successful join | Joined player(s) |
| `QUEUE_UPDATED` | Party queue change | Party members |
| `MATCH_FOUND` | After commit + persist | All 10 match players |
| `SERVER_READY` | After allocator success | All 10 match players |
| `MATCH_CANCELLED` | Accept timeout / cancel / alloc fail | All 10 |
| `REQUEUED` | After cancel with requeue | All 10 |
| `MATCH_COMPLETED` | Sim complete + rating update | All 10 |

---

## 8. Party Workflow

```mermaid
sequenceDiagram
  participant L as Party Leader
  participant A as API
  participant D as PostgreSQL
  participant R as Redis

  L->>A: POST /parties {leader_id}
  A->>D: INSERT party OPEN

  L->>A: POST /parties/:id/members {player_id}
  A->>D: add member (same region, IDLE)
  A->>R: XADD QUEUE_UPDATED

  L->>A: POST /matchmaking/join
  A->>R: joinMany.lua (all members, same joinedAt)
  A->>D: party status QUEUED

  Note over A,R: Worker keeps party on one team

  alt leader leave while queued
    L->>A: POST /matchmaking/leave
    A->>R: leave all members
    A->>D: party OPEN
  end
```

Constraints: max **5** per party; only the **leader** may join or leave the queue; non-leader join attempts return 409.

---

## 9. Game Server Allocation

```mermaid
sequenceDiagram
  participant W as Worker
  participant L as Lifecycle
  participant D as PostgreSQL
  participant AL as Allocator :8081
  participant OB as Outbox → Stream

  W->>L: Allocate(matchID)
  L->>D: status SERVER_ALLOCATING
  L->>AL: POST /allocate {match_id, region}
  AL->>D: pick AVAILABLE server → ALLOCATING
  AL-->>L: {server_id, host, port, token}

  alt ALLOC_FAIL_RATE > 0 (demo)
    AL-->>L: error
    L->>L: CancelMatch + requeue 10 players
  else success
    L->>D: SetAssignment + accept_deadline + outbox SERVER_READY
    OB-->>API: stream → WebSocket
  end

  Note over L: On cancel: POST /release {server_id}
```

Allocator is a **simulated** pool backed by the `game_servers` table — there is no real game process.

---

## 10. Claim Lease Safety (Multi-Worker)

```mermaid
sequenceDiagram
  participant W1 as Worker A
  participant W2 as Worker B
  participant R as Redis
  participant D as PostgreSQL

  par same tick
    W1->>R: Claim 10 players (token A)
    W2->>R: Claim same 10 (token B)
  end
  R-->>W1: OK
  R-->>W2: CONFLICT (claim lost)

  W1->>D: INSERT match
  W1->>R: Commit(token A) → MATCHED
  W1->>W1: Allocate server

  Note over W2: retries next tick

  alt W1 dies after claim, before commit
    R->>R: lease expires (5s)
    R->>R: SweepExpired → QUEUED
  end
```

---

## 11. Observability Workflow

```mermaid
flowchart TB
  subgraph apps [Go Services]
    API[api /metrics /readyz]
    WRK[worker /metrics :9090]
    ALLOC[allocator /healthz]
  end

  subgraph telemetry [Telemetry]
    MET[Prometheus metrics<br/>matches, claims, wait time, WS]
    TRACE[OTLP → Jaeger<br/>claim · persist · allocate spans]
    LOG[slog text → stdout]
  end

  subgraph viz [Dashboards]
    GRAF[Grafana<br/>matchmaking.json]
    JAEG[Jaeger UI<br/>trace waterfall]
  end

  API --> MET
  WRK --> MET
  API --> TRACE
  WRK --> TRACE
  ALLOC --> TRACE
  MET --> GRAF
  TRACE --> JAEG
```

Key metrics: `matches_created`, `claim_failures`, `alloc_failures`, `queue_wait_seconds`, `worker_tick_duration`, `ws_connections`.

---

## 12. CI / Load Test Workflow

```mermaid
flowchart LR
  GH[GitHub Actions CI] --> TEST[go test ./...]
  GH --> BUILD[docker build backend + frontend]

  subgraph load [Compose profile: load]
    SEED[load-seed SQL] --> K6[k6 join.js]
    K6 --> API[api:8080]
  end
```

---

## 13. Data Ownership Summary

| Concern | Store | Why |
|---------|-------|-----|
| Live queue order | Redis ZSET `queue:{mode}:{region}` | Sub-ms ordering, atomic Lua |
| Player occupancy | Redis HASH `player_state:{id}` | Fast join/leave/claim |
| Claim leases | Redis `claims:expiring` | Crash recovery |
| Player profiles | Postgres `players` | Durable identity, rating, ping |
| Parties | Postgres `parties` + `party_members` | Relational integrity |
| Match history | Postgres `matches` + `match_players` | ACID, audit trail |
| Lifecycle events | Postgres `outbox` → Redis Stream | At-least-once delivery |
| Game servers | Postgres `game_servers` | Allocator pool |
| WebSocket routing | In-memory Hub per API pod | Presence in Redis |

---

## 14. Quick Reference — Happy Path Timeline

```
T+0s    Player clicks Find Match → 10 join Redis queue (party + fillers)
T+0.5s  Worker tick: select 10, claim, persist, commit
T+0.5s  MATCH_FOUND → outbox → stream → WebSocket
T+0.5s  Allocate game server → SERVER_READY + 15s accept deadline
T+1–15s Players click Ready (POST /matches/:id/accept)
T+15s   All accepted → IN_GAME (8s sim by default)
T+23s   MATCH_COMPLETED, ratings ±25
T+*     Player returns → self IDLE; others stay MATCHED until they return
```

---

*Generated from the BEMATCHSERVICE V10 codebase. For API request/response details see [docs/api.md](docs/api.md); for deep implementation notes see [PROJECT_ARCHITECTURE_HANDBOOK.md](PROJECT_ARCHITECTURE_HANDBOOK.md).*
