# Game Matchmaking Service (V6)

Docker-first 5v5 matchmaking backend. The host only needs **Docker Desktop** (or Docker Engine + Compose). Do not install Go, Node, Redis, or PostgreSQL locally.

V6 adds **multiple matchmaking workers** with atomic `CLAIMED` leases (they expire if a worker crashes) and optional `Idempotency-Key` headers on JOIN/LEAVE. Events stay on Redis pub/sub. There is no Kafka, no Redis Streams, and no game-server simulator yet.

## Quick start

```bash
cp .env.example .env   # optional; compose has the same defaults
docker compose up --build
```

Wait until `api` is healthy, then the API is at `http://localhost:8080` and the lobby UI is at `http://localhost:3000`.

### Useful commands

```bash
docker compose up --build
docker compose up --build --scale worker=2
docker compose up -d
docker compose ps
docker compose logs -f api
docker compose logs -f worker
docker compose logs -f frontend
docker compose exec redis redis-cli
docker compose exec postgres psql -U matchmaking -d matchmaking
docker compose run --rm migrations
docker compose down
docker compose down -v   # destroys the postgres volume; use carefully
```

If you have `make`: `make up`, `make up-workers` (two workers), `make down`, `make logs-api`, `make test`.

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
4. Wait for the cinematic **MATCH FOUND** board (WebSocket `MATCH_FOUND`, with status poll as fallback). Quality score, team averages, and ping stats appear there.
5. **Return to lobby** releases **you** to `IDLE` and opens the lobby so you can queue again. The other nine players stay `MATCHED` and locked on the roster. Use **Switch** in the lobby header to go back to agent select. To unlock everyone at once:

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
| `GET` | `/healthz` | Liveness |
| `POST` | `/matchmaking/join` | Body: `player_id`, `game_mode`, `region`. Optional header `Idempotency-Key`. Leader join queues the whole party |
| `POST` | `/matchmaking/leave` | Body: `player_id`. Optional header `Idempotency-Key`. Leader leave dequeues the party |
| `POST` | `/matchmaking/return` | Body: `player_id`. `MATCHED` → `IDLE` for this player only. `CLAIMED` conflicts |
| `GET` | `/matchmaking/status?player_id=` | `IDLE`, `QUEUED`, `CLAIMED`, or `MATCHED` |
| `GET` | `/ws/matchmaking?player_id=` | WebSocket: `QUEUE_JOINED`, `QUEUE_UPDATED`, `MATCH_FOUND` |
| `GET` | `/players/{playerId}` | Seed player profile (includes `latency_ms`) |
| `GET` | `/matches/{matchId}` | Two teams of 5, quality score, ping stats |
| `POST` | `/parties` | Body: `leader_id` |
| `GET` | `/parties/{partyId}` | Party + members |
| `POST` | `/parties/{partyId}/members` | Body: `player_id` |
| `DELETE` | `/parties/{partyId}/members/{playerId}` | Query: `actor_id` |
| `POST` | `/parties/{partyId}/disband` | Body: `leader_id` |

State machine: `IDLE → QUEUED → CLAIMED → MATCHED`. Leave: `QUEUED → IDLE`. Leader leave dequeues the whole party. Join/leave/return all conflict while `CLAIMED` (not a lobby you can return from). `POST /matchmaking/return` sends a `MATCHED` player back to `IDLE`; the other players in that match stay `MATCHED` until they return or Redis is cleared.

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

# Poll status — expect MATCHED and the same match_id
curl -s "http://localhost:8080/matchmaking/status?player_id=00000000-0000-4000-8000-000000000001"

# Copy match_id from the previous response
curl -s http://localhost:8080/matches/<match_id>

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

## Tests

```bash
docker compose --profile test run --rm test
```

## Layout

- `cmd/api` — REST + WebSocket server
- `cmd/worker` — match loop
- `internal/matchmaking` — join/leave/status, expanding MMR + ping windows, party packing, snake-draft teams
- `internal/notification` — WebSocket hub + Redis pub/sub events
- `internal/party` — party domain
- `internal/queue` — Redis queue, Lua join/leave/claim/commit/lease
- `internal/repository` — Postgres
- `migrations/` — schema + seed players
- `web/` — React lobby (Vite); built in the frontend image
- `docker/` — Dockerfiles (API, worker, migrations, frontend)

Code changes: rebuild with `docker compose up --build api worker`. UI changes: `docker compose up --build frontend`.
