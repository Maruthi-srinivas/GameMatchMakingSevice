# Game Matchmaking Service (V1)

Docker-first 5v5 matchmaking backend. The host only needs **Docker Desktop** (or Docker Engine + Compose). Do not install Go, Redis, or PostgreSQL locally.

V1 provides REST join/leave/status, a worker that matches **10 players into two teams of 5**, Redis queues, and Postgres persistence. There is no WebSocket layer and no game-server simulator yet.

## Quick start

```bash
cp .env.example .env   # optional; compose has the same defaults
docker compose up --build
```

Wait until `api` is healthy, then the API is at `http://localhost:8080` and the test UI is at `http://localhost:3000`.

### Useful commands

```bash
docker compose up --build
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

If you have `make`: `make up`, `make down`, `make logs-api`, `make test`.

## Test UI

A vanilla HTML console is served by nginx on port 3000 and proxies the V1 APIs (no CORS, no npm).

```bash
docker compose up --build
```

Open [http://localhost:3000](http://localhost:3000). Then:

1. Confirm the header badge shows **API ok**.
2. Click **Queue first 10**. Auto-poll should move `player01`–`player10` from `QUEUED` to `MATCHED`.
3. Inspect the match board (two teams of 5) and the request log.
4. Click `player11` (row click selects only that player), then **Join selected** — that player stays `QUEUED`.
5. Click **Leave selected** — `player11` returns to `IDLE`.
6. Join a `MATCHED` player again to see **409**. Use Lookup with `00000000-0000-4000-8000-000000000099` or **Unknown UUID (404)** for **404**. Clear Mode/Region and join for **400**. Change Mode while a player is queued and join again for **409**.

Rebuild only the UI after static file changes: `docker compose up --build frontend`.

## Seed players

Migrations insert 20 demo players in region `na`. Use these UUIDs as `player_id`:

| Username | UUID | Rating |
|---|---|---|
| player01 | `00000000-0000-4000-8000-000000000001` | 800 |
| player02 | `00000000-0000-4000-8000-000000000002` | 860 |
| player03 | `00000000-0000-4000-8000-000000000003` | 920 |
| player04 | `00000000-0000-4000-8000-000000000004` | 980 |
| player05 | `00000000-0000-4000-8000-000000000005` | 1040 |
| player06 | `00000000-0000-4000-8000-000000000006` | 1100 |
| player07 | `00000000-0000-4000-8000-000000000007` | 1160 |
| player08 | `00000000-0000-4000-8000-000000000008` | 1220 |
| player09 | `00000000-0000-4000-8000-000000000009` | 1280 |
| player10 | `00000000-0000-4000-8000-000000000010` | 1340 |
| player11 | `00000000-0000-4000-8000-000000000011` | 1400 |
| player12 | `00000000-0000-4000-8000-000000000012` | 1460 |
| player13 | `00000000-0000-4000-8000-000000000013` | 1520 |
| player14 | `00000000-0000-4000-8000-000000000014` | 1580 |
| player15 | `00000000-0000-4000-8000-000000000015` | 1640 |
| player16 | `00000000-0000-4000-8000-000000000016` | 1700 |
| player17 | `00000000-0000-4000-8000-000000000017` | 1760 |
| player18 | `00000000-0000-4000-8000-000000000018` | 1820 |
| player19 | `00000000-0000-4000-8000-000000000019` | 1880 |
| player20 | `00000000-0000-4000-8000-000000000020` | 1940 |

## API

Full request/response examples: [docs/api.md](docs/api.md).

| Method | Path | Notes |
|---|---|---|
| `GET` | `/healthz` | Liveness |
| `POST` | `/matchmaking/join` | Body: `player_id`, `game_mode`, `region` |
| `POST` | `/matchmaking/leave` | Body: `player_id`. Only from `QUEUED` |
| `GET` | `/matchmaking/status?player_id=` | `IDLE`, `QUEUED`, or `MATCHED` |
| `GET` | `/players/{playerId}` | Seed player profile |
| `GET` | `/matches/{matchId}` | Two teams of 5 after a match |

State machine in V1: `IDLE → QUEUED → MATCHED`. Leave: `QUEUED → IDLE`. `MATCHED` is terminal until Redis is cleared.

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

- `cmd/api` — REST server
- `cmd/worker` — match loop
- `internal/matchmaking` — join/leave/status, ranking, snake-draft teams
- `internal/queue` — Redis queue, Lua join/leave/claim
- `internal/repository` — Postgres
- `migrations/` — schema + seed players
- `web/` — vanilla test console
- `docker/` — Dockerfiles (API, worker, migrations, frontend)

Code changes: rebuild with `docker compose up --build api worker`. UI changes: `docker compose up --build frontend`.
