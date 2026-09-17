# BEMATCHSERVICE — 20-Minute Interview Talk Track

**Audience:** a senior software engineer  
**Goal:** sound like you built and *thought through* this system, not like you memorized a README  
**Codebase version this file describes:** **V10** (API + worker + allocator, Redis Streams + outbox, Prometheus/Grafana/Jaeger, k8s manifests, k6 load tests)  
**How to use this file:** read **Section 0** once. Before the interview, speak **Section 1** out loud twice with a timer. Use **Sections 2–8** as the “I actually understand this” backup.

> The older `PROJECT_ARCHITECTURE_HANDBOOK.md` is still useful for Redis Lua and the matching engine, but it was written for **V6**. It still says “no Kubernetes / no Prometheus / events are pub/sub.” That is no longer true. Trust **this file + the current README** for the live architecture.

---

# 0. How to talk so a senior takes you seriously

A senior is not grading whether you remember every env var. They are grading:

1. **Can you explain the product in one sentence?**
2. **Do you know where state lives, and what happens if that store dies?**
3. **Can you walk one request all the way through the system?**
4. **Do you name trade-offs without being asked?**
5. **Do you know what is *demo-shaped* vs what would ship to millions of players?**
6. **When you don’t know something, do you say so and then reason?**

**Tone:** “Here is the problem. Here is the design. Here is why Redis instead of Postgres for the queue. Here is what breaks. Here is what I would change first.”

**Never say:** “It’s a simple matchmaking app.”  
**Do say:** “It is a teaching system that implements the *same hard invariants* a real ranked queue has: don’t double-match a player, don’t split a party, don’t mix regions, don’t hold a reservation forever if the worker dies.”

**If they interrupt:** stop. Answer the question. Then ask “want me to finish the lifecycle, or go deeper on that?” Seniors respect that more than a rehearsed monologue.

---

# 1. The 20-minute talk (speak this)

Timings are a script, not a law. If they want depth, skip Section 1.5 and go to 1.6.

| Clock | What you cover |
|---|---|
| 0:00–1:30 | Product + real-world analog |
| 1:30–4:00 | Architecture map (who talks to whom) |
| 4:00–8:00 | One match, end to end |
| 8:00–12:00 | The hard internals (Lua claim, leases, expanding windows) |
| 12:00–15:00 | Lifecycle after MATCH_FOUND (allocate, accept, complete) |
| 15:00–18:00 | Trade-offs, what is good, what is fake |
| 18:00–20:00 | Security, failure modes, what you’d productionize |

---

## 1.1 Opening (90 seconds) — “what is this and why does it exist?”

> “This is a **5v5 ranked matchmaking service**, the kind of backend a game like Valorant or League of Legends needs *before* anyone is in a game server.
>
> The product problem is not ‘put 10 people in a room.’ The product problem is: **group 10 players of similar skill, in the same region, with similar ping, keep pre-made parties on the same team, and never put the same player into two matches at once — even if two workers crash and retry at the same time.**
>
> There is no real shooter attached. Identity is a seeded UUID, not a login. That is deliberate: the repo is a **portfolio / interview system** that implements production-shaped patterns — atomic Redis Lua, claim leases, an outbox, a simulated game-server fleet, metrics and traces — on a tiny pool of 25 demo agents plus a k6 load fleet.
>
> Players open a React lobby, join a regional queue, a Go worker forms the match, a separate **allocator** process hands out one of 20 simulated servers, everyone clicks Ready, a fake match runs for a few seconds, ratings move, and they return to lobby.”

If they ask “so it’s a toy?”:

> “The *population* is a toy. The *invariants* are not. Double-matching, party integrity, lease expiry, and dual-write between Redis and Postgres are the same bugs that page on-call at a real studio.”

---

## 1.2 Architecture map (2.5 minutes)

Draw this on a whiteboard if you can. If not, narrate it as boxes.

```
Browser (React lobby :3000)
    │  nginx same-origin proxy  (/matchmaking, /ws, /parties, /matches)
    ▼
API process  (Go, :8080)          Worker process  (Go, no public HTTP)
    │  REST + WebSocket               │  ticker every 500ms
    │                                 │  claim → persist → commit → allocate
    ▼                                 ▼
Redis 7                               Postgres 16
  • queue ZSET                        • players, parties, matches
  • player_state HASH                 • game_servers (20 simulated boxes)
  • CLAIMED leases                    • outbox (durable events)
  • Redis Stream matchmaking:events
                                      Allocator process (:8081)
                                        POST /allocate, /release
```

Say this out loud:

> “This is a **modular monolith**, not a microservice mesh. One Go module, three binaries from one Docker image: **api**, **worker**, **allocator**. That is a real production pattern — same code, different process roles — because the API is request-driven and the matcher is a loop. They scale independently. I can run `docker compose up --scale worker=2` without changing the algorithm.
>
> **Hot state lives in Redis.** Who is queued, who is claimed, who is matched. We need sorted-by-wait-time plus an atomic ‘take these 10 or take none’ operation. Postgres cannot cheaply do that under two competing workers.
>
> **Cold / durable state lives in Postgres.** Player identity, match history, which simulated server is busy, and the **outbox** so MATCH_FOUND is not a fire-and-forget pub/sub message.
>
> **The lobby never talks to Redis or Postgres.** nginx on port 3000 serves the SPA and proxies API + WebSocket to `:8080`, so the browser stays same-origin. No CORS fight in the demo.”

**Terms you just used (if they look confused, define them in one line):**

- **Modular monolith** — one deployable codebase split into packages (`internal/matchmaking`, `internal/queue`…), not 12 services.
- **Hot vs cold state** — hot = must be fast and is allowed to vanish on Redis restart; cold = must survive restarts.
- **Same-origin / reverse proxy** — browser thinks it is talking to `localhost:3000`; nginx secretly forwards `/matchmaking` to the API.

---

## 1.3 One match, end to end (4 minutes) — this is the money walkthrough

Tell it as a story. Seniors remember stories.

> “Imagine I pick agent VEX, invite one friend, click Find Match.”

**Step 1 — Join**

> “The UI `POST /matchmaking/join` with `player_id`, `game_mode: ranked_5v5`, `region: na`. There is **no auth**. The body *is* the identity. That is a demo choice I will come back to in security.
>
> The API loads the player (and their party, if the joiner is the leader) from Postgres — rating and ping come from the `players` row, not from the client body, so you cannot lie about MMR in the join JSON.
>
> Then a **Lua script** runs on Redis atomically: set `player_state` to `QUEUED`, `ZADD` them onto `queue:ranked_5v5:na` scored by join timestamp. If they are already `CLAIMED` or `MATCHED`, Redis returns conflict and we HTTP 409. Leader join queues the whole party so they enter as one unit.”

**Step 2 — The lobby cheat that you must admit**

> “With only 25 seeded players, one human click cannot fill a 5v5. The React client **silently joins idle same-region agents** as fillers (`web/src/lib/fill.js`). That is a demo orchestrator in the browser, not a backend bot service. I would never ship that. In production the population fills the queue. I keep it because it makes the cinematic lobby work on a laptop.”

**Step 3 — Worker tick**

> “The worker wakes every 500ms. First it **sweeps expired claims** — anyone left in `CLAIMED` after a 5-second lease goes back to `QUEUED`. That is crash safety.
>
> If the NA queue has at least 10 people, it reads the oldest ~30 candidates. It applies **expanding MMR and ping windows**: when you just queued, you only match people within 300 rating and 50ms ping. Every 5 seconds those windows grow, capped at 2000 MMR / 400ms, so you are not stuck forever, but you are not thrown into a 800 vs 1600 stomp at second zero.
>
> If there is a party, it **packs units** (a party of 3 is one unit of size 3, never split). If everyone is solo, it picks the 10 closest to the oldest waiting seed, then **snake-drafts** teams so the best player doesn’t all land on team 1.”

**Step 4 — Claim, persist, commit (the dual-write protocol)**

> “This is the most important 20 seconds of the interview.
>
> 1. **Claim in Redis first.** Lua: all 10 must still be `QUEUED`. If yes, all become `CLAIMED` with a `claim_token` and a 5s lease. If any one is gone, **zero** are claimed. Two workers cannot split the same 10. The loser retries next tick.
> 2. While Postgres insert might be slow, a goroutine **renews the lease** so it doesn’t expire mid-write.
> 3. **Insert the match row + 10 match_players + an outbox event in one Postgres transaction.**
> 4. If SQL fails: **Release** the claim, players go back to `QUEUED`. We do *not* leave a match in SQL for people who were never committed.
> 5. If SQL succeeds: **Commit Lua** `CLAIMED → MATCHED` using the same fencing token. Now they are occupied.
> 6. **Then** we allocate a game server. Allocation is *after* commit on purpose. We do not hold `CLAIMED` during HTTP to the allocator.”

**Step 5 — The player finds out**

> “MATCH_FOUND is written to the outbox in the same SQL transaction. An API background loop relays unpublished outbox rows onto a **Redis Stream** `matchmaking:events`. Each API replica `XREAD`s the stream and the in-process **WebSocket hub** pushes to the right sockets. If the socket is dead, the UI still **polls GET /matchmaking/status** — HTTP is the source of truth, the stream is a faster hint.
>
> Then allocator assigns `gs-03.sim:7703` plus a connection token. Status becomes `READY`. Fifteen seconds to click Ready. Miss it → match `CANCELLED`, all 10 requeued. All accept → simulated `IN_GAME` for ~8 seconds → `COMPLETED`, winners +25 rating, losers −25, server released back to the pool.”

Pause. Let them ask. If they don’t:

> “That protocol — reserve hot state, persist durable state, then commit occupancy — is how you avoid the nightmare of ‘Postgres has a match but Redis already gave those players to another worker.’”

---

## 1.4 The internals they will poke (4 minutes)

### Atomic Lua (say: “LOO-uh”)

> “Redis commands are individually atomic, but ‘check 10 players then write 10 hashes plus a ZSET’ is many commands. Between command 3 and 4 another worker could steal a player. **Lua scripts execute as one Redis operation** — no other command interleaves. That is why join, leave, claim, commit, expire, and release are Lua in `internal/queue/scripts.go`, not a pipeline of GET/SET from Go.”

### Leases and fencing tokens

> “`CLAIMED` is not a user-facing happy path. It is a **short lock**. If the worker dies after claim and before commit, `SweepExpired` puts them back. The `claim_token` is a **fencing token**: Renew/Commit/Release only succeed if you present the token the claim created. A stale worker that woke up late cannot commit over a newer claim.”

### Expanding windows (the product design, not just code)

> “Matchmaking is a **trade-off between fairness and wait time**. Tight windows = better games, longer queues. Wide windows = instant games, stomps. We encode that as a function of wait: `window = base + floor(wait / 5s) * step`, clamp to max. Cost to rank candidates is `|ratingDiff| + 2 * |pingDiff|` so ping is weighted harder than one MMR point — a 25ms player should not sit with a 170ms player until they have waited.”

### Parties and snake draft

> “A 3-stack must not be 2 on one team and 1 on the other. Packing treats the party as a bin of size 3 in a knapsack of 10, then `AssignPartyTeams` puts the whole unit on the team with room and lower rating sum.
>
> All-solo matches use **snake draft**: sort by rating descending, assign teams `1,2,2,1,1,2,2,1,1,2`. That is the same idea as drafting in sports — first pick team A, next two team B — so average MMR stays close. Quality score is `1000 - ratingSpread - 2*teamDelta - latencySpread`, persisted on the match row so we can judge the matcher later.”

### Outbox vs “just publish”

> “If we PUBLISH MATCH_FOUND and then crash before clients see it, or if we publish before SQL commits, you get ghost matches or silent matches. The **transactional outbox** writes the event row in the *same* Postgres transaction as the match. A relay loop `XADD`s to the stream and marks `published_at`. At-least-once delivery. Clients should be idempotent on `match_id` / `event_id`. We still poll status so a lost WebSocket is not a lost match.”

### Observability (show you operated it, not only coded it)

> “V9 added Prometheus metrics (`/metrics`, `/readyz`), Grafana dashboards, Jaeger traces. A worker tick is a trace: `processQueue` → claim → persist → commit → allocate. I can kill a worker, watch `CLAIMED` requeue in ~5s, and see the **Worker down** alert when `up{job="worker"}` disappears. That is how you debug this class of system in the real world — not with `fmt.Println`.”

---

## 1.5 After MATCH_FOUND — why a real game is not done at ‘found’ (3 minutes)

> “A real studio’s matchmaker does not stop at 10 names. The next failures are *more* common than ‘couldn’t find 10 people’:
>
> - **No game server in that region** — we have 20 simulated servers. k6 at 1000 VUs will plateau when the fleet is saturated. That is the capacity number, not a load-test bug.
> - **Someone AFKs the accept screen** — 15s timeout cancels and requeues everyone. Harsh but correct: you cannot start a 5v5 with 9.
> - **Allocation HTTP fails** — `ALLOC_FAIL_RATE=1` forces it. We cancel, release, requeue. We do **not** leave them MATCHED with no server.
>
> Redis occupancy is `IDLE → QUEUED → CLAIMED → MATCHED`.  
> Postgres match status is `MATCHED → SERVER_ALLOCATING → READY → IN_GAME → COMPLETED` (or `CANCELLED`).
>
> Two state machines on purpose. Redis answers ‘can this person queue again?’ Postgres answers ‘what is this match doing?’”

---

## 1.6 What is actually good vs what is a demo (3 minutes)

**Say the good parts first, then volunteer the wounds.** That is critical thinking.

**Good (I would keep in production):**

- Split API / worker / allocator processes
- Redis Lua all-or-nothing claim + lease + fencing token
- Region-sharded queues (`ranked_5v5:na` vs `eu`)
- Expanding dual windows (skill *and* ping)
- Party-as-unit packing
- Outbox + stream + poll fallback
- Liveness vs readiness (`/healthz` vs `/readyz`)
- Failure injection knobs (`ALLOC_FAIL_RATE`, kill worker)
- Same image, three commands — ops simplicity

**Demo / would not ship as-is:**

- **No authentication.** Anyone can join as any UUID, accept any match, complete any match and pick a winner.
- **Client-side fillers** impersonate other players.
- **WebSocket `CheckOrigin` returns true** — any website can open a socket.
- **Redis has no AUTH, no persistence.** Restart Redis = all queues gone by design. Fine for demo, catastrophic if you pretended it was durable.
- **Postgres password `matchmaking` in compose, `sslmode=disable`.**
- **Flat ±25 rating** is not Glicko/TrueSkill; it is a sim.
- **Allocator is in-process HTTP to a fake fleet**, not Kubernetes GameServer CRs or Agones.
- **Stream `XREAD` is not a consumer group** — every API replica reads the whole stream from last ID in memory. Restart replays last 50. Fine at demo scale.

**The honest one-liner:**

> “This is a **correct small-scale design** for the matchmaking *core*, with production patterns around failure, and a deliberately insecure demo shell around identity.”

---

## 1.7 Security, vulnerabilities, close (2 minutes)

> “If you asked me to productionize in 90 days, security is week one, not a polish pass.
>
> **Broken access control (OWASP A01):** `player_id` in the JSON body is the session. I can dequeue you, accept for you, cancel your match, or `POST /matches/{id}/complete` with `winner_team: 1` and rewrite MMR.
>
> **IDOR on WebSocket:** `GET /ws/matchmaking?player_id=<anyone>` and I receive their MATCH_FOUND, including **connection_token** once the server is ready.
>
> **No rate limit** — I can join/leave flood or exhaust the 20 servers.
>
> **No TLS**, Grafana `admin/admin`, metrics unauthenticated.
>
> **What I would do:** an auth gateway (JWT or session cookie) so the server takes identity from the token, not the body; CSRF on cookie auth; origin allowlist on WS; rate limits per account and per IP; Redis AUTH + private network; never return connection tokens to anyone except the ten participants after accept; move fillers to a trusted bot service; unique partial index so a player cannot be in two OPEN parties.
>
> The matchmaker’s *integrity* (Lua claim) is actually strong. The *perimeter* is intentionally missing. I would rather say that than pretend the Lua makes the HTTP API safe.”

Stop. Ask: “Where do you want to go deeper — the claim protocol, the matcher, or productionizing?”

---

# 2. Glossary (read this if a word is fuzzy)

Each term: **what it is** → **why this project uses it**.

### Product / game terms

| Term | Meaning | Here |
|---|---|---|
| **Matchmaking** | Algorithm that groups players into a fair game | Core of the repo |
| **5v5 / ranked** | Two teams of five, skill-based | Only mode: `ranked_5v5` |
| **MMR / rating** | Number approximating skill (Match Making Rating) | Integer on `players.rating`; ±25 on sim complete |
| **Ping / latency** | Round-trip time to a region’s servers, in milliseconds | `players.latency_ms`; high-ping NA cluster is player11–15 |
| **Region** | Geographic queue shard (NA, EU) | NA never matches EU. Separate Redis ZSETs |
| **Party / stack** | Pre-made group that must stay together | Max 5; leader join queues all |
| **Ready check** | “Accept match” before the game starts | 15s default; miss → cancel + requeue |
| **Smurf** | High-skill player on a new low-MMR account | Not handled. Would live in identity/anti-cheat, not this matcher |

### System design terms

| Term | Meaning | Here |
|---|---|---|
| **API (Application Programming Interface)** | Contract of HTTP routes | `internal/http/server.go` |
| **REST** | HTTP verbs + resource URLs | `POST /matchmaking/join`, `GET /matches/{id}` |
| **WebSocket** | Long-lived TCP so server can push events | `GET /ws/matchmaking?player_id=` |
| **Polling** | Client asks “any news?” on a timer | Fallback if WS drops |
| **SPA (Single Page App)** | One HTML page, JS swaps views | React + Vite lobby |
| **Reverse proxy** | Server that forwards requests | nginx in `docker/frontend/nginx.conf` |
| **CORS** | Browser rule: page on origin A cannot call origin B unless allowed | Avoided by proxying through :3000 |
| **Process vs thread** | OS process has its own memory | api / worker / allocator are **separate processes** |
| **Horizontal scaling** | Run more copies of the same service | `--scale worker=2`; k8s `worker-na` 2 replicas |
| **Stateless API** | API node does not keep the queue in its RAM | Queue is in Redis; **but** WS connections *are* local to that API replica |
| **Modular monolith** | One repo, clear packages, not a mesh | `internal/*` |
| **Dual-write** | Update two stores for one business event | Redis claim then Postgres insert then Redis commit |
| **Source of truth** | Which store you believe on conflict | Occupancy: Redis. Match document: Postgres. Events: outbox then stream. UI: poll status if WS lies |
| **Idempotency** | Doing the same request twice has the same effect | Repeat join same mode/region is OK; optional `Idempotency-Key` header replays stored JSON |
| **409 Conflict** | HTTP “this is not allowed in current state” | Join while MATCHED, accept when not READY |
| **Lease** | Time-limited reservation | 5s `CLAIMED` |
| **Fencing token** | Secret that proves *you* hold the lease | `claim_token` UUID |
| **Optimistic concurrency** | Assume no conflict, abort if state changed | Claim Lua fails if someone left |
| **Pessimistic lock** | Lock the row/queue first | *Not* used for the whole region (that would serialize one worker per region) |
| **At-least-once vs at-most-once** | Duplicate delivery vs lost delivery | Outbox + stream is at-least-once; old pub/sub was closer to at-most-once (lost if you weren’t subscribed) |
| **Consumer group** | Redis Streams feature: many workers split messages | **Not used.** Every API replica reads all events |
| **Transactional outbox** | Event row in the same DB transaction as the business write | `outbox` table, migration 000006 |
| **CAP theorem (loosely)** | You pick consistency vs availability under partition | Redis restart **drops queues** (availability of hot path, durability sacrificed). Postgres keeps matches |
| **Liveness probe** | “Is the process up?” | `GET /healthz` — does **not** check Redis/Postgres |
| **Readiness probe** | “Can I take traffic?” | `GET /readyz` pings Redis + Postgres, 503 if not |
| **12-factor** | Config from env, processes, disposability | `internal/config/config.go` |

### Data stores

| Term | Meaning | Here |
|---|---|---|
| **PostgreSQL** | Relational database, durable, transactions (ACID) | Players, matches, parties, servers, outbox |
| **Transaction (TX)** | All SQL in the TX commits or none does | Match + players + outbox insert |
| **ACID** | Atomic, Consistent, Isolated, Durable | Why match create is a TX |
| **Migration** | Versioned SQL schema change | `migrations/000001` … `000006` |
| **Redis** | In-memory data structure server | Queue + occupancy + stream |
| **HASH** | Redis map of fields | `player_state:{id}` → status, match_id, token |
| **ZSET (sorted set)** | Redis set ordered by a numeric score | Queue ordered by join time |
| **Lua** | Script Redis runs atomically | `internal/queue/scripts.go` |
| **Pub/Sub** | Fire-and-forget broadcast | **V6.** V8+ uses **Streams** |
| **Redis Stream** | Append-only log you can `XREAD` | `matchmaking:events`, maxlen ~10k |
| **TTL** | Time to live | Queue entries, idempotency keys, WS presence |

### Matching algorithm

| Term | Meaning | Here |
|---|---|---|
| **Candidate window** | How many queued players the worker considers | Default 30 (`CANDIDATE_WINDOW`) |
| **Expanding window** | Allowed MMR/ping gap grows with wait | Base 300 / 50ms, +50 every 5s |
| **Seed** | The oldest (or first) player whose window we try to fill | Fairness: oldest gets first chance |
| **Cost function** | Number that says how “far” two players are | `\|Δrating\| + 2*\|Δping\|` |
| **DFS packing** | Depth-first search to pick units that sum to 10 | First feasible pack, not globally optimal MMR |
| **Snake draft** | Alternate picks so teams stay even | `snakeOrder = 1,2,2,1,1,2,2,1,1,2` |
| **Quality score** | After-the-fact fairness metric | `1000 - spread - 2*teamDelta - latSpread` |

### Infra / ops

| Term | Meaning | Here |
|---|---|---|
| **Docker / Compose** | Containers + a YAML of the whole stack | Daily path: `docker compose up --build` |
| **Kubernetes (k8s)** | Cluster orchestrator | `deploy/k8s`, kind-ready; not required for demo |
| **kind** | Kubernetes IN Docker, local cluster | README V10 |
| **Replica** | Another copy of a Deployment | `worker-na` × 2 |
| **Prometheus** | Scrapes `/metrics`, stores time series | `:9091` |
| **Grafana** | Dashboards + alerts on Prometheus | `:3001` admin/admin |
| **Jaeger** | Trace UI | `:16686` |
| **OpenTelemetry (OTEL)** | Standard for traces/metrics | Worker spans on claim/persist/commit |
| **p95** | 95% of requests faster than this | k6 wants join p95 < 500ms |
| **k6** | Load test tool | `load/k6/join.js`, 100→1000 VUs |
| **GitHub Actions** | CI on push/PR | `gofmt`, `go vet`, `go test`, image builds, migrate up/down/up |

### Security terms (say these correctly)

| Term | Meaning | Here |
|---|---|---|
| **Authentication** | Prove who you are | **Missing** |
| **Authorization** | Prove you may do this action | **Missing** (anyone with a UUID) |
| **JWT** | Signed token carrying identity | Not used |
| **IDOR (Insecure Direct Object Reference)** | Change an ID in the URL/body, see someone else’s data | WS and GET match |
| **CSRF** | Trick a logged-in browser into submitting a form | Less relevant with no cookies; would matter after cookie auth |
| **XSS** | Inject JS into the page | Standard SPA risk; not the main hole |
| **TLS / HTTPS** | Encrypt traffic | Compose is HTTP on localhost |
| **Secret** | Password, token, key | Default DB password committed in examples |
| **Connection token** | Short-lived secret to join a game server | Stored on match row, sent over WS |
| **Rate limiting** | Cap requests per IP/account | **Missing** |
| **OWASP** | Common web vuln catalog | Broken access control is the headline |

---

# 3. Real-world use case (how this maps to a live game)

## What a player thinks is happening

1. Open client, party up with friends.  
2. Click **Find Match**.  
3. Watch estimated wait.  
4. **MATCH FOUND** — see teams, ping, server.  
5. Click **Accept**.  
6. Load into a game server.  
7. Play. Win/loss updates rank.  
8. Back to lobby.

## What is *actually* happening in a studio (and in this repo)

| Player moment | Real production | This repo |
|---|---|---|
| Click Find Match | Game client calls matchmaking API with a **session token**; party service confirms membership | `POST /join` with raw `player_id`; party in Postgres |
| Searching | You sit in a **regional skill bucket** in memory/Redis; ETA from historical wait | ZSET per `mode:region`; no ETA model |
| Fairness vs time | Live ops tunes window curves per playlist | Env vars `MMR_*` / `LATENCY_*` |
| Match found | Ten seats reserved; **cannot queue elsewhere** | Lua `CLAIMED` then `MATCHED` |
| Get a server | **Allocator** (Agones, custom fleet, cloud VMs) picks a box in-region | HTTP to `allocator` process, 20 rows in `game_servers` |
| Accept | All 10 must ready; deserter penalties | 15s timeout, requeue everyone (no deserter MMR penalty) |
| In game | Dedicated server, anti-cheat, reconnect | Timer `MATCH_DURATION_MS` (~8s), random-ish winner |
| Ranked update | Glicko-2 / TrueSkill, placements, decay | ±25 and `rating_history` |
| Live ops | Dashboards: queue depth, wait p99, dodge rate | Grafana Matchmaking dashboard |

**Why NA vs EU never mix:** a 200ms transatlantic game feels unplayable. This is a **product constraint encoded as a shard key**, not a filter inside one global list. Sharding at enqueue time is cheaper than “try to match then reject.”

**Why ping is a first-class window:** two players in “NA” can still be 25ms vs 170ms (cross-country or bad routing). Skill-only matchmaking creates “I have 30ms, they have 180ms, I lose every fight.” Weighting ping in `matchCost` is the engineering translation of that complaint.

**Why parties are units:** if you queue with your friend and the matcher splits you, the feature is broken and you never use it again. Correctness here is more important than perfect MMR.

**Why leases exist:** workers die. Deploys happen. If “I picked these 10” is only in one process’s RAM, those 10 are stuck until a human flushes Redis. A 5-second lease is the difference between a blip and a 30-minute incident.

---

# 4. How the application is built (system design)

## 4.1 Components and responsibilities

| Component | Binary / image | Responsibility | What it must not do |
|---|---|---|---|
| **frontend** | nginx + built React | UI, filler joins, WS + poll | Must not be the source of truth |
| **api** | `/app/api` | HTTP, WS hub, outbox relay, stream read | Must not form matches (that races workers) |
| **worker** | `/app/worker` | Select, claim, persist, commit, lifecycle ticks | Must not serve player HTTP |
| **allocator** | `/app/allocator` | Lease a `game_servers` row | Must not know about MMR |
| **postgres** | official image | Durable truth | Must not be the live queue |
| **redis** | official image | Queue, occupancy, stream | Must not be treated as durable match history |
| **migrations** | one-shot container | Schema | Exits 0 |
| **prometheus / grafana / jaeger** | observability | See and alert | Not on the match path |

This split is **real-world**: matchmaking workers are CPU/tick heavy and dangerous if they share request threads with user HTTP. Allocators are a different failure domain (fleet empty vs matcher empty).

## 4.2 Redis key design (the hot path)

You do not need to recite every key. You need this picture:

- `queue:{mode}:{region}` — ZSET, score = join time. **Oldest first.**
- `player_state:{uuid}` — HASH: `status`, `match_id`, `claim_token`, `party_id`, rating, ping snapshot
- `claims:expiring` — ZSET of claim deadlines so Sweep is `ZRANGEBYSCORE` not a full scan
- `matchmaking:events` — Stream of JSON payloads
- idempotency keys — replay JOIN/LEAVE responses

**Why a ZSET not a LIST:** you need “oldest N” plus random access by player for leave. A list is O(n) to pull someone out of the middle.

**Why HASH not one JSON blob:** Lua can `HGET status` without decoding JSON. Status checks are the hot path.

## 4.3 The claim protocol (draw this)

```
        Worker A                         Redis                         Worker B
           │                               │                               │
           │  select 10 in Go (not locked) │                               │
           │                               │                               │
           │  EVAL claimLua  [10 ids, token A, lease]                      │
           │──────────────────────────────►│                               │
           │     all QUEUED? → CLAIMED     │                               │
           │◄──── OK ──────────────────────│                               │
           │                               │  EVAL claimLua [overlapping]
           │                               │◄──────────────────────────────│
           │                               │  someone CLAIMED → return 0   │
           │                               │──────────────────────────────►│
           │                               │                    retry later│
           │  INSERT match TX + outbox     │                               │
           │  (Postgres)                   │                               │
           │  EVAL commitLua token A       │                               │
           │  CLAIMED → MATCHED            │                               │
```

**If Worker A dies after claim, before commit:**

```
SweepExpired: now > lease → status QUEUED, back on ZSET
Worker B’s next tick can match them.
```

**If Postgres insert fails:**

```
Release(token A) → QUEUED. No match row (TX rolled back).
```

**If commit fails after SQL success (rare, ugly):**

Postgres has a match, Redis still CLAIMED/QUEUED. This is a **known dual-write hole**. Production: a reconciler job “SQL MATCHED + Redis not MATCHED → commit or cancel.” Worth saying out loud — seniors love that you see it.

**If MATCH_FOUND publish fails:**

Outbox row still unpublished; relay retries. Client can poll. This is why outbox exists.

## 4.4 Matching engine (fairness)

**Solo path**

1. Sort candidates by `joined_at` (oldest seed first).  
2. For each seed, compute windows from *that seed’s* wait.  
3. Eligible = within rating window AND ping window of the seed.  
4. Sort eligible by cost to seed, take 10.  
5. Snake teams.

**Party path**

1. Group into units. Skip units larger than 5.  
2. Same expanding windows on **unit average** rating/ping.  
3. DFS: start from seed unit, pick other units whose sizes sum to 10. First success wins (greedy order by cost). **Not** the globally fairest 10.  
4. Assign whole units to teams with capacity ≤ 5 and lower rating sum.

**Interview honesty:** “Packing is NP-ish; we DFS on N≤30. At 10k in a bucket I would pre-bucket by rating band, not DFS the whole ZSET.”

## 4.5 Event path (V8+)

```
Worker SQL TX: matches + match_players + outbox(MATCH_FOUND)
        │
        ▼
API RelayOutbox every 200ms: XADD stream, SET published_at
        │
        ▼
Each API: XREAD → Hub.Dispatch → WebSocket frames to Recipients()
        │
        ▼
Client also polls GET /status  (match_id, match_status, server)
```

Join/leave queue updates can `XADD` directly (lost if Redis dies — acceptable; status poll heals).

**Why not Kafka?** At this scale Redis Stream is enough. Kafka would add partitions, consumer groups, ops cost. I would consider Kafka/NATS when multiple *different* consumers need the log (analytics, anti-cheat, match history service) with retention measured in days.

**Why not only WebSocket?** Mobile networks drop sockets. HTTP status is the contract.

## 4.6 Kubernetes (V10 talking point)

Compose is how you develop. Manifests in `deploy/k8s`:

- Region-sharded workers: `worker-na` only watches `ranked_5v5:na`, `worker-eu` only EU.  
- Two NA replicas still cannot double-match because of Lua.  
- Probes: liveness `/healthz`, readiness `/readyz`.

**Why shard workers by region:** so EU ticks do not compete with NA on the same process; blast radius of a bad deploy; later you pin a Redis cluster hash slot per region.

---

# 5. Critical thinking: why these choices (and the alternatives)

Seniors ask “why not X?” Your job is to show you considered X.

### Why not Postgres `FOR UPDATE SKIP LOCKED` as the queue?

`SKIP LOCKED` is excellent for **job queues** (email worker grabs one row). Matchmaking is “pick a *set* of 10 that satisfy MMR/ping/party constraints, or pick none.” That set is computed in Go from a snapshot. You still need a multi-player compare-and-swap. Redis Lua is the CAS. You *could* do a SQL transaction locking 10 player rows — it works at low QPS and becomes a deadlock museum at high QPS.

### Why not one lock around the whole NA queue?

A single Redis `SETNX lock:na` would serialize workers. Simple. Throughput = 1 matcher per region. This repo uses **optimistic claim** so two workers can form *disjoint* matches in the same ZSET (e.g. two skill clusters). Choose lock if conflict rate is huge (tiny pool — ironically our 25-player demo *is* high conflict). Choose leases if the pool is large.

### Why claim Redis *before* Postgres, not after?

If you insert SQL first, then claim: a player can **leave** between insert and claim. You now have a match row containing a player who is IDLE. Compensating deletes are painful. Claim-first means the match row only exists for reserved people. Cost: you can have a claim with no SQL (lease expires). That is the easier residue.

### Why not hold CLAIMED during allocate?

Allocation can take 100ms–seconds and can fail. Holding CLAIMED blocks leave/return and extends the blast of a slow allocator. Commit to MATCHED, then allocate; on failure cancel + requeue. README is explicit: allocation happens **after** Lua commit.

### Why expanding windows instead of one huge pool?

A 300 MMR band at t=0 is a **product** decision: protect new queues from stomps. Expansion is the safety valve so a 2am NA queue still pops. Live ops tunes the curve. Encoding it as env vars means you can A/B `MMR_BASE_RANGE` without a code change.

### Why snake vs “optimize team delta”?

Snake is O(n log n) sort + a table. Min-diff partition of 10 ratings is nicer and still tiny. Snake is explainable to a designer (“like a draft”). I would A/B and store `algo_version` on the match — the handbook’s staff answer is still right.

### Why a simulated allocator at all?

Without it, MATCH_FOUND is a lie — in production the next outage is **fleet empty**, not **queue empty**. k6 plateauing at 20 servers teaches capacity. `ALLOC_FAIL_RATE` teaches the cancel path.

### Why Docker-first?

Interviewers can clone and run without installing Go/Node. That is a product decision for the repo itself.

---

# 6. How good is it? (quality bar)

Grade it the way a senior would.

| Dimension | Grade | Why |
|---|---|---|
| Matchmaking invariants | **A−** | All-or-nothing claim, parties, regions, leases, tests around claim/engine |
| Failure handling | **B+** | Kill worker, alloc fail, accept timeout, readyz — actually demoable |
| Event reliability | **B** | Outbox is the right pattern; stream fan-out is naive (no consumer group) |
| Operability | **B+** | Metrics, traces, Grafana alerts, CI, k8s manifests |
| Code structure | **A−** | Clear `internal/` boundaries, stdlib HTTP, no ORM soup |
| Algorithm sophistication | **B** | Expanding windows + packing; not TrueSkill, not global optimum |
| Security | **D** | Correct for a local demo; unacceptable on a public IP |
| Realism of “game” | **C** | Sim match, client fillers, 25 agents |
| Scale story | **B−** | k6 + 20 servers is honest; Redis single instance, no cluster |

**Overall:** an unusually strong portfolio backend if you can **explain the holes**. A weak one if you pretend it is production-ready.

Hidden gems worth name-dropping (proves you read code):

- Fencing token on commit/renew/release  
- Lease renew *during* persist  
- Quality persisted for later analysis  
- `CheckOrigin: true` — you noticed the WS hole  
- Client filler as a design smell you admit  
- Dual state machines Redis vs Postgres  
- BOM strip in JSON decode for Windows curl  

---

# 7. Trade-offs (memorize 6)

1. **Fairness vs wait time** — tight windows vs expanding. We expand.  
2. **Consistency vs crash recovery** — short CLAIMED freeze (cannot leave) vs stuck forever. We freeze 5s.  
3. **Optimistic claim vs region lock** — more parallelism, more wasted select work on conflict.  
4. **Redis speed vs durability** — restart Redis wipes queues; we accept it and document it.  
5. **Outbox extra write vs lost MATCH_FOUND** — we pay a row + relay loop.  
6. **Client fillers vs “can’t demo 5v5 locally”** — we paid security and honesty for a cinematic UI.  
7. **Modular monolith vs microservices** — one DB, one repo, faster iteration; party/match/player cannot deploy/fail independently. Correct at this size.  
8. **Snake draft vs optimal teams** — explainability vs slightly better quality.  
9. **Streams without consumer groups** — simple fan-out to all APIs; duplicate work and restart semantics are weaker than Kafka.  
10. **Flat ±25 MMR vs Glicko** — sim speed vs rank integrity.

---

# 8. Vulnerabilities and security (talk like an adult)

Do not giggle “there’s no auth lol.” Frame it: **trust boundary is the laptop.** Anything that can `curl localhost:8080` is God.

## 8.1 Critical (would be P0 on a public deployment)

**1. Unauthenticated identity (`player_id` in body)**  
Attack: enqueue, dequeue, ready-check, cancel, complete as any seed UUID.  
Impact: grief the queue, farm rating via `/complete`, deny service to the demo.  
Fix: authenticate; server sets `player_id` from the token. Body may only contain match preferences.

**2. WebSocket IDOR + `CheckOrigin: true`** (`internal/http/ws.go`)  
Attack: any origin, any `player_id` query. Receive MATCH_FOUND, SERVER_READY, **connection_token**.  
Impact: steal lobby intel; in a real game, steal server join tokens.  
Fix: session cookie / token; origin allowlist; bind socket to authenticated user only.

**3. Client filler impersonation** (`web/src/lib/fill.js`)  
Attack: the UI already joins other UUIDs; an attacker can do the same with curl for all 25.  
Fix: fillers are a **privileged bot** with a service token, or you don’t fill at all.

**4. Unauthenticated allocator** (`POST /allocate` on :8081)  
In Compose, allocator is on the Docker network. If published, anyone allocates/releases the fleet.  
Fix: mTLS or internal mesh only; never expose :8081.

**5. Unauthenticated `/matches/{id}/complete`**  
Attack: pick winner, write `rating_history`.  
Fix: only the game server (service identity) or a trusted sim job may complete.

## 8.2 High

- **No rate limits** — join/leave/status storms; WS connection exhaustion on one API.  
- **Grafana admin/admin**, metrics public — information disclosure (queue depth, traces).  
- **Default Postgres password, `sslmode=disable`, Redis no AUTH** — fine on `matchmaking-net`, lethal on `0.0.0.0`.  
- **connection_token on GET status** — anyone who can guess/see `player_id` gets it.  
- **Idempotency-Key stored in Redis** — without auth, keys are a replay cache for whoever holds the key string.

## 8.3 Medium / design holes (integrity, not just HTTP)

- **Dual-write residue:** SQL success + commit fail. Needs a reconciler.  
- **Clock skew on leases:** expire time is worker Unix ms in a ZSET; two workers with drifted clocks expire early/late. Production: Redis `TIME` inside Lua.  
- **Party races:** `ActiveByPlayer LIMIT 1` without `FOR UPDATE` — two concurrent creates.  
- **Return-to-lobby releases one Redis occupancy** — the other nine stay MATCHED until they return (demo lock). Easy to confuse with a bug.  
- **Requeue after cancel** may snapshot latency poorly (code can pass `LatencyMs: 0` on requeue path) — worth reading `requeuePlayers` before claiming ping is always preserved.  
- **DFS packing not optimal** — a 5+5 of far MMR might win over a fairer mix because first seed packs first.  
- **Stream replay of last 50** on API boot can re-fire old events to new sockets (at-least-once). UI must ignore stale types or same `match_id`.  
- **Redis persistence off** — operator error `restart redis` is a mass logout of occupancy. Documented, still a footgun.  
- **k6 / seed load players** are extra UUIDs; still no auth.

## 8.4 What is actually solid

- Join does **not** trust client-supplied rating/ping.  
- Claim is atomic all-or-nothing.  
- Conflict states (CLAIMED/MATCHED) reject join/leave.  
- Outbox is in the match transaction.  
- Ready vs live probes exist.  
- UUID validation on inputs (format, not auth).  
- WS read limit 512 bytes, pong deadlines — basic connection hygiene.

## 8.5 90-day productionization (if they ask “what next?”)

Week 1–2: authn/z, TLS, secrets, origin, rate limits, kill client fillers.  
Week 3–4: reconciler for Redis/SQL drift; Redis AUTH + AOF/replication story; unique indexes for party membership.  
Week 5–8: region-sharded Redis; real allocator (or Agones); proper ready-check penalties; Glicko.  
Week 9–12: SLO on wait p95 and dodge rate; chaos tests in CI; load test the *matcher*, not only join HTTP; abuse detection.

---

# 9. Timed variants if they only give you 10 minutes

**10-minute cut**

1. Product (45s)  
2. Boxes: API / worker / Redis / Postgres / allocator (1 min)  
3. Claim → SQL → commit → outbox (3 min)  
4. Expanding windows + parties (2 min)  
5. No auth + client fillers + what you’d fix (2 min)  
6. “Questions?”  

**5-minute elevator**

> “5v5 ranked matcher. Redis ZSET per region, Go worker every 500ms, Lua claims ten players with a 5-second lease so two workers can’t double-book, Postgres stores the match and an outbox event, then we allocate one of 20 simulated servers and ready-check. Hot state is Redis (vanishes on restart); matches are durable. The lobby is React behind nginx. It’s a demo without login — the interesting part is the reservation protocol and the fairness windows, not the cinematic UI.”

**30-second**

> “Docker-first 5v5 matchmaking: Redis Lua occupancy, leased claims, expanding MMR/ping windows, party packing, Postgres matches plus outbox, simulated game servers, WS + poll.”

---

# 10. Questions they will ask — short answers

**Q: What happens if two workers pick the same 10?**  
A: Both run select in memory. Only one Lua claim succeeds. The other gets `ErrClaimFailed`, increments `matchmaking_claim_failures_total`, retries next tick.

**Q: What if the worker dies after claim?**  
A: Lease ~5s, SweepExpired requeues. Demo: `docker kill` a worker.

**Q: Why Lua?**  
A: Multi-key occupancy change must not interleave. Redis transactions (`MULTI`) are not the same as Lua for “abort if any player not QUEUED.”

**Q: Where is the source of truth?**  
A: “Can I queue?” Redis. “What was the match?” Postgres. “Did the client hear?” Best-effort stream; poll to heal.

**Q: Why not Kafka?**  
A: One event type, demo scale, already on Redis. Outbox is the portability layer — the relay could `XADD` or produce to Kafka later without changing the worker TX.

**Q: How do you scale to 1M DAU?**  
A: Shard queues by region and skill band; many worker groups; Redis Cluster with hash tags `{na}`; API replicas + a WS gateway or sticky sessions; don’t poll 25 players every 2s — subscribe; real population so you delete client fillers; allocator fleet autoscales; matcher becomes the CPU cost (packing).

**Q: What’s the worst bug in this design?**  
A: Security: unauthenticated player_id. Integrity: SQL commit vs Redis commit hole. Product: fillers in the browser.

**Q: How do you test this?**  
A: Engine unit tests (windows, parties, snake). Redis claim tests (miniredis/real). `go test` in CI. k6 for join latency. Manual failure injection. I would add an HTTP integration suite next.

**Q: healthz vs readyz?**  
A: healthz = process alive (Compose keeps it up even if Redis is paused). readyz = 503 if Redis or Postgres down so k8s stops sending traffic.

**Q: Why Go?**  
A: Great for long-running workers, stdlib HTTP, easy static binaries in Docker, Lua called from a thin client. Not because “Go is fast” as a slogan — because the worker is a loop with well-understood concurrency (`renewWhile` goroutine + tick).

**Q: What’s unused / leftover you found?**  
A: Older handbook lists dead fields (`Hub.outbound`, `Event.Position`). Mentioning one leftover shows you read code. Don’t list six — that’s showing off.

---

# 11. Whiteboard diagrams (practice drawing)

### 11.1 Request path

```
Player → nginx :3000 → api :8080 → Postgres (load player)
                              → Redis Lua join
                              → XADD QUEUE_JOINED
                     ← 200 { status: QUEUED }
Worker tick → Redis candidates → engine → Lua claim
           → Postgres TX (match + outbox)
           → Lua commit
           → HTTP allocator
API relay → Stream → Hub → WebSocket MATCH_FOUND / SERVER_READY
```

### 11.2 Occupancy vs match status

```
Redis:     IDLE ──join──► QUEUED ──claim──► CLAIMED ──commit──► MATCHED ──return/complete──► IDLE
                         │                    │                    │
                         leave                expire/release        cancel requeue
                         ▼                    ▼
                        IDLE                QUEUED

Postgres:  MATCHED → SERVER_ALLOCATING → READY → IN_GAME → COMPLETED
                 ↘ cancel from several states → CANCELLED
```

### 11.3 Failure table (memorize)

| Failure | What players see | Recovery |
|---|---|---|
| Worker killed mid-claim | Still “searching” ~5s | Lease expire, other worker matches |
| Postgres down at persist | Searching, claim released | Retry next ticks; `/readyz` 503 on API |
| Redis down | Join fails; readyz 503 | Queues gone if Redis had no persistence |
| Allocator down / fail rate 1 | MATCH_FOUND then cancel/requeue | Grafana alloc alert |
| API replica dies | WS drop; poll still works if another API | Stream catch-up is weak; poll saves you |
| Player doesn’t accept | Cancel at deadline | All 10 requeued |
| Redis restarted | Everyone IDLE in hot state | SQL matches remain; occupancy unlocked |

---

# 12. Cheat-sheet numbers (only if asked)

| Thing | Default |
|---|---|
| Match size | 10 |
| Max party | 5 |
| Worker tick | 500ms |
| Candidate window | 30 |
| Claim lease | 5s |
| MMR base / step / max | 300 / +50 per 5s / 2000 |
| Ping base / step / max | 50ms / +50 per 5s / 400ms |
| Latency weight in cost | 2 |
| Accept timeout | 15s |
| Simulated match | ~8s |
| Rating delta | ±25 |
| Simulated servers | 20 |
| Seed players | 25 (15 NA, 10 EU) |
| Stream maxlen | ~10,000 approx |
| Quality | `max(0, 1000 - spread - 2*Δ - latSpread)` |

---

# 13. File map (if they say “show me in the repo”)

| Concern | Path |
|---|---|
| Routes | `internal/http/server.go` |
| WebSocket origin hole | `internal/http/ws.go` (`CheckOrigin: true`) |
| Join/leave rules | `internal/matchmaking/service.go` |
| MMR, packing, snake, quality | `internal/matchmaking/engine.go` |
| Tick, claim, persist, commit, allocate | `internal/matchmaking/worker.go` |
| Accept / timeout / complete | `internal/matchmaking/lifecycle.go` |
| Lua | `internal/queue/scripts.go` |
| Outbox relay + stream | `internal/notification/bus.go` |
| Allocator HTTP | `internal/gameserver/http.go`, `cmd/allocator/main.go` |
| Metrics | `internal/obs/metrics.go` |
| Compose | `docker-compose.yml` |
| Client filler smell | `web/src/lib/fill.js` |
| API contract | `docs/api.md` |
| Runbook | `README.md` |

---

# 14. Practice checklist the night before

- [ ] Speak Section 1 out loud in **18 minutes**. Cut filler adjectives.  
- [ ] Draw claim/persist/commit from memory.  
- [ ] Explain healthz vs readyz in one sentence.  
- [ ] Admit: no auth, client fillers, WS origin.  
- [ ] Explain why NA/EU are separate keys, not a `WHERE region=` after pairing.  
- [ ] Explain why allocation is after commit.  
- [ ] Have one “I would do this differently” that isn’t on a blog (reconciler for SQL/Redis; Redis TIME in Lua; fillers as a bot).  
- [ ] If they have Docker: know `docker compose up --build`, UI `:3000`, API `:8080`, Grafana `:3001`.  
- [ ] Do **not** claim you built Agones, Kafka, or real anti-cheat.  
- [ ] If you don’t remember a default number, say “it’s env-configurable; lease defaults to five seconds in config.” That is better than inventing 3s.

---

# 15. Closing line (optional)

> “If you remember one thing: we treat ten players as a **single reservation**. Lua either takes all of them or none, the reservation expires if we die, and the durable match plus the event are committed together in Postgres before we tell the client the world has changed.”

That sentence is the system. Everything else is detail.

---

*You do not need to sound like you interned at Riot. You need to sound like you understand reservations, dual writes, and trust boundaries — because that is what this repo actually teaches.*
