# BEMATCHSERVICE V10 API

Base URL: `http://localhost:8080`  
Content-Type: `application/json`  
Auth: none. Identify players with `player_id` (UUID).

Error body (all failures):

```json
{ "error": "message" }
```

| Status | When |
|---|---|
| 400 | Bad JSON, missing fields, invalid UUID |
| 404 | Player or match not found |
| 409 | Player already queued, claimed, or matched; or `Idempotency-Key` reused with a different request |
| 500 | Internal error |

---

## 1. GET /healthz

Liveness check for Docker.

**Response 200**

```json
{ "status": "ok" }
```

```bash
curl.exe -s http://localhost:8080/healthz
```

---

## 2. GET /readyz

Readiness. Pings Redis and Postgres. Docker healthchecks stay on `/healthz` so a brief blip does not restart the API.

**Response 200**

```json
{ "status": "ok", "checks": [{ "name": "redis", "ok": true }, { "name": "postgres", "ok": true }] }
```

**Response 503** if a dependency is down.

```bash
curl.exe -s http://localhost:8080/readyz
```

---

## 3. GET /metrics

Prometheus text exposition (API). Worker exposes the same path on `:9090`. Allocator on `:8081`.

```bash
curl.exe -s http://localhost:8080/metrics | findstr matchmaking
```

---

## 4. POST /matchmaking/join

Enqueue a player. Idempotent if already queued for the same `game_mode` + `region`. Optional header `Idempotency-Key` (max 128 chars, stored ~10 minutes): replay the first response for the same key + player + mode + region without a second queue mutation. The same key with a different player, mode, region, or operation returns 409. No `request_id` in the JSON body.

**Body**

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "game_mode": "ranked_5v5",
  "region": "na"
}
```

**Response 200**

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "QUEUED",
  "game_mode": "ranked_5v5",
  "region": "na"
}
```

- 404 if player does not exist
- 409 if already `QUEUED` for a different mode/region, or already `CLAIMED` / `MATCHED`
- Ping is **not** in the join body. The worker uses `players.latency_ms`.
- Region in the body selects the queue (`queue:{mode}:{region}`). NA and EU never mix.

```bash
curl.exe -s -X POST http://localhost:8080/matchmaking/join ^
  -H "Content-Type: application/json" ^
  -H "Idempotency-Key: join-player01-1" ^
  -d "{\"player_id\":\"00000000-0000-4000-8000-000000000001\",\"game_mode\":\"ranked_5v5\",\"region\":\"na\"}"
```

---

## 5. POST /matchmaking/leave

Leave the queue. Allowed only from `QUEUED`. Idempotent if already `IDLE`. Optional `Idempotency-Key` header (same replay rules as join).

**Body**

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001"
}
```

**Response 200**

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "IDLE"
}
```

- 409 if player is `CLAIMED` or `MATCHED` (use `POST /matchmaking/return` only after `MATCHED`)

---

## 6. POST /matchmaking/return

Release **only this player** from a live match back to `IDLE`. Other players in the same match stay `MATCHED`. Idempotent if already `IDLE`. Does not change the Postgres match row.

**Body**

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001"
}
```

**Response 200**

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "IDLE"
}
```

- 404 if the player does not exist
- 409 if the player is `QUEUED` (use `POST /matchmaking/leave`) or `CLAIMED` (wait for commit or lease expiry)

---

## 7. GET /matchmaking/status

Poll current matchmaking state.

**Query:** `player_id` (required UUID)

**Response 200**

Idle:

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "IDLE"
}
```

Queued:

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "QUEUED",
  "game_mode": "ranked_5v5",
  "region": "na"
}
```

Claimed (brief window while a worker holds the lease; not a lobby you can leave or return from):

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "CLAIMED",
  "game_mode": "ranked_5v5",
  "region": "na",
  "match_id": "7feedaed-f162-4494-9df7-8e25e7246035"
}
```

Matched:

```json
{
  "player_id": "00000000-0000-4000-8000-000000000001",
  "status": "MATCHED",
  "game_mode": "ranked_5v5",
  "region": "na",
  "match_id": "7feedaed-f162-4494-9df7-8e25e7246035"
}
```

Statuses: `IDLE` → `QUEUED` → `CLAIMED` → `MATCHED`. `POST /matchmaking/return` sends a `MATCHED` player back to `IDLE` without releasing the rest of the match. `CLAIMED` conflicts on join, leave, and return until the worker commits or the lease expires and players are requeued.

```bash
curl.exe -s "http://localhost:8080/matchmaking/status?player_id=00000000-0000-4000-8000-000000000001"
```

---

## 5. GET /players/{playerId}

Seed player profile.

**Response 200**

```json
{
  "id": "00000000-0000-4000-8000-000000000001",
  "username": "player01",
  "rating": 800,
  "region": "na",
  "latency_ms": 25,
  "created_at": "2026-08-19T14:11:41.68451Z"
}
```

```bash
curl.exe -s http://localhost:8080/players/00000000-0000-4000-8000-000000000001
```

---

## 6. GET /matches/{matchId}

Match after the worker claims 10 players, persists the row, commits the lease to `MATCHED`, and (V7) allocates a simulated server. Status moves `MATCHED` → `SERVER_ALLOCATING` → `READY` → `IN_GAME` → `COMPLETED` (or `CANCELLED`).

**Response 200**

```json
{
  "id": "7feedaed-f162-4494-9df7-8e25e7246035",
  "game_mode": "ranked_5v5",
  "region": "na",
  "status": "MATCHED",
  "created_at": "2026-08-19T14:14:40.604484Z",
  "quality_score": 460,
  "rating_spread": 540,
  "team_delta": 0,
  "avg_latency_ms": 34,
  "latency_spread": 18,
  "teams": [
    {
      "team": 1,
      "players": [
        {
          "player_id": "00000000-0000-4000-8000-000000000002",
          "username": "player02",
          "rating_at_match": 860
        }
      ]
    },
    {
      "team": 2,
      "players": []
    }
  ]
}
```

```bash
curl.exe -s http://localhost:8080/matches/<match_id>
```

---

## 7. GET /ws/matchmaking?player_id=

WebSocket. Reconnect and call `GET /matchmaking/status` for authoritative state.

Events:

```json
{ "type": "QUEUE_JOINED", "player_id": "...", "game_mode": "ranked_5v5", "region": "na" }
```

```json
{ "type": "QUEUE_UPDATED", "player_ids": ["..."], "game_mode": "ranked_5v5", "region": "na", "queue_size": 4 }
```

```json
{ "type": "MATCH_FOUND", "match_id": "...", "player_ids": ["..."], "game_mode": "ranked_5v5", "region": "na", "teams": [] }
```

`MATCH_FOUND` is emitted after Postgres persist and Lua commit (`CLAIMED` → `MATCHED`), via the outbox → Redis Stream. Clients may poll `CLAIMED` for a few hundred milliseconds first.

```json
{ "type": "SERVER_READY", "match_id": "...", "server_id": "gs-01", "server_host": "gs-01.sim", "server_port": 7701, "connection_token": "...", "player_ids": [] }
```

```json
{ "type": "MATCH_CANCELLED", "match_id": "...", "player_ids": [] }
```

```json
{ "type": "REQUEUED", "match_id": "...", "player_ids": [] }
```

```json
{ "type": "MATCH_COMPLETED", "match_id": "...", "winner_team": 1, "player_ids": [] }
```

Match lifecycle events use a Postgres outbox + Redis Stream `matchmaking:events` (`XREAD`, not a consumer group). Queue join/update events `XADD` the same stream. Kafka is not used.

---

## 8. POST /matches/{matchId}/accept

Body `{ "player_id": "<uuid>" }`. Allowed only while the match is `READY`. Sets `accepted_at`. Idempotent if already accepted. When all 10 have accepted, status becomes `IN_GAME`.

## 9. POST /matches/{matchId}/cancel

Body `{ "player_id": "<uuid>" }`. Allowed from `MATCHED` / `SERVER_ALLOCATING` / `READY`. Cancels the whole match, releases the sim server, requeues every still-`MATCHED` player, and emits `MATCH_CANCELLED` + `REQUEUED`.

## 10. POST /matches/{matchId}/complete

Optional body `{ "winner_team": 1 }`. Allowed from `IN_GAME`. Writes `match_results` and `rating_history` (±25 MMR, clamped 0–3000), clears Redis occupancy, releases the server. The worker also auto-completes after `MATCH_DURATION_MS` (default 8000).

---

## 11. Parties

**POST /parties** body `{ "leader_id": "<uuid>" }`

**GET /parties/{partyId}**

**POST /parties/{partyId}/members** body `{ "player_id": "<uuid>" }` — party must be `OPEN`, max 5.

**DELETE /parties/{partyId}/members/{playerId}?actor_id=** — leader or self. Removing the leader disbands.

**POST /parties/{partyId}/disband** body `{ "leader_id": "<uuid>" }`

Leader `POST /matchmaking/join` queues every member as one unit. They are assigned to the same team. Parties larger than 5 cannot queue. Party members cannot join or leave the queue on their own.

Response:

```json
{
  "id": "...",
  "leader_id": "...",
  "status": "OPEN",
  "members": [
    { "player_id": "...", "username": "player01", "rating": 800, "latency_ms": 25, "leader": true }
  ]
}
```

---

## Summary

| # | Method | Path | Purpose |
|---|---|---|---|
| 1 | GET | `/healthz` | Liveness |
| 2 | GET | `/readyz` | Redis + Postgres readiness |
| 3 | GET | `/metrics` | Prometheus metrics |
| 4 | POST | `/matchmaking/join` | Enter queue (leader queues party). Optional `Idempotency-Key` |
| 5 | POST | `/matchmaking/leave` | Leave queue (leader leaves party). Optional `Idempotency-Key` |
| 6 | POST | `/matchmaking/return` | Leave match for this player only (`MATCHED` → `IDLE`) |
| 7 | GET | `/matchmaking/status` | Poll state |
| 8 | GET | `/players/{playerId}` | Player profile |
| 9 | GET | `/matches/{matchId}` | Match + teams + quality + ping + server |
| 10 | POST | `/matches/{matchId}/accept` | Ready check |
| 11 | POST | `/matches/{matchId}/cancel` | Cancel and requeue |
| 12 | POST | `/matches/{matchId}/complete` | Result + MMR |
| 13 | GET | `/ws/matchmaking` | Queue/match events |
| 14 | POST | `/parties` | Create party |
| 15 | GET | `/parties/{partyId}` | Party details |
| 16 | POST | `/parties/{partyId}/members` | Add member |
| 17 | DELETE | `/parties/{partyId}/members/{playerId}` | Remove member |
| 18 | POST | `/parties/{partyId}/disband` | Disband party |

Observability UIs (Compose): Grafana `http://localhost:3001`, Jaeger `http://localhost:16686`, Prometheus `http://localhost:9091`.
