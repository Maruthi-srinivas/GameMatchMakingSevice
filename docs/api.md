# BEMATCHSERVICE V5 API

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
| 409 | Player already queued (different queue) or already matched |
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

## 2. POST /matchmaking/join

Enqueue a player. Idempotent if already queued for the same `game_mode` + `region`.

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
- 409 if already `QUEUED` for a different mode/region, or already `MATCHED`
- Ping is **not** in the join body. The worker uses `players.latency_ms`.
- Region in the body selects the queue (`queue:{mode}:{region}`). NA and EU never mix.

---

## 3. POST /matchmaking/leave

Leave the queue. Allowed only from `QUEUED`. Idempotent if already `IDLE`.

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

- 409 if player is `MATCHED` (use `POST /matchmaking/return` instead)

---

## 3b. POST /matchmaking/return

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
- 409 if the player is `QUEUED` (use `POST /matchmaking/leave`)

---

## 4. GET /matchmaking/status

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

Statuses: `IDLE` → `QUEUED` → `MATCHED`. `POST /matchmaking/return` sends a `MATCHED` player back to `IDLE` without releasing the rest of the match.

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

Match after the worker claims 10 players (two teams of 5).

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

`SERVER_READY` is not in V5. Kafka / Redis Streams are not used.

---

## 8. Parties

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
| 2 | POST | `/matchmaking/join` | Enter queue (leader queues party) |
| 3 | POST | `/matchmaking/leave` | Leave queue (leader leaves party) |
| 4 | POST | `/matchmaking/return` | Leave match for this player only (`MATCHED` → `IDLE`) |
| 5 | GET | `/matchmaking/status` | Poll state |
| 6 | GET | `/players/{playerId}` | Player profile |
| 7 | GET | `/matches/{matchId}` | Match + teams + quality + ping |
| 8 | GET | `/ws/matchmaking` | Queue/match events |
| 9 | POST | `/parties` | Create party |
| 10 | GET | `/parties/{partyId}` | Party details |
| 11 | POST | `/parties/{partyId}/members` | Add member |
| 12 | DELETE | `/parties/{partyId}/members/{playerId}` | Remove member |
| 13 | POST | `/parties/{partyId}/disband` | Disband party |

Not in V5: accept, cancel, complete, game-server allocate, `SERVER_READY`, Kafka.
