# BEMATCHSERVICE V1 API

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

- 409 if player is `MATCHED`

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

Statuses: `IDLE` → `QUEUED` → `MATCHED`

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

## Summary

| # | Method | Path | Purpose |
|---|---|---|---|
| 1 | GET | `/healthz` | Liveness |
| 2 | POST | `/matchmaking/join` | Enter queue |
| 3 | POST | `/matchmaking/leave` | Leave queue |
| 4 | GET | `/matchmaking/status` | Poll state |
| 5 | GET | `/players/{playerId}` | Player profile |
| 6 | GET | `/matches/{matchId}` | Match + teams |

Not in V1: accept, cancel, complete, WebSocket, game-server allocate.
