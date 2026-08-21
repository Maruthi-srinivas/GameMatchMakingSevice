const POLL_MS = 1000;
const HEALTH_MS = 4000;
const LOG_LIMIT = 60;

const SEED_PLAYERS = [
  { id: "00000000-0000-4000-8000-000000000001", username: "player01", rating: 800,  region: "na", latency_ms: 25 },
  { id: "00000000-0000-4000-8000-000000000002", username: "player02", rating: 860,  region: "na", latency_ms: 27 },
  { id: "00000000-0000-4000-8000-000000000003", username: "player03", rating: 920,  region: "na", latency_ms: 29 },
  { id: "00000000-0000-4000-8000-000000000004", username: "player04", rating: 980,  region: "na", latency_ms: 31 },
  { id: "00000000-0000-4000-8000-000000000005", username: "player05", rating: 1040, region: "na", latency_ms: 33 },
  { id: "00000000-0000-4000-8000-000000000006", username: "player06", rating: 1100, region: "na", latency_ms: 35 },
  { id: "00000000-0000-4000-8000-000000000007", username: "player07", rating: 1160, region: "na", latency_ms: 37 },
  { id: "00000000-0000-4000-8000-000000000008", username: "player08", rating: 1220, region: "na", latency_ms: 39 },
  { id: "00000000-0000-4000-8000-000000000009", username: "player09", rating: 1280, region: "na", latency_ms: 41 },
  { id: "00000000-0000-4000-8000-000000000010", username: "player10", rating: 1340, region: "na", latency_ms: 43 },
  { id: "00000000-0000-4000-8000-000000000011", username: "player11", rating: 800,  region: "na", latency_ms: 150 },
  { id: "00000000-0000-4000-8000-000000000012", username: "player12", rating: 860,  region: "na", latency_ms: 157 },
  { id: "00000000-0000-4000-8000-000000000013", username: "player13", rating: 920,  region: "na", latency_ms: 164 },
  { id: "00000000-0000-4000-8000-000000000014", username: "player14", rating: 980,  region: "na", latency_ms: 171 },
  { id: "00000000-0000-4000-8000-000000000015", username: "player15", rating: 1040, region: "na", latency_ms: 178 },
  { id: "00000000-0000-4000-8000-000000000016", username: "player16", rating: 800,  region: "eu", latency_ms: 30 },
  { id: "00000000-0000-4000-8000-000000000017", username: "player17", rating: 860,  region: "eu", latency_ms: 35 },
  { id: "00000000-0000-4000-8000-000000000018", username: "player18", rating: 920,  region: "eu", latency_ms: 40 },
  { id: "00000000-0000-4000-8000-000000000019", username: "player19", rating: 980,  region: "eu", latency_ms: 45 },
  { id: "00000000-0000-4000-8000-000000000020", username: "player20", rating: 1040, region: "eu", latency_ms: 50 },
];

const state = {
  selected: new Set(),
  statuses: {},
  lastMatchId: "",
  pollTimer: null,
  healthTimer: null,
  sockets: {},
  wsCount: 0,
  party: null,
};

const $ = (id) => document.getElementById(id);

function gameMode() {
  return $("game-mode").value.trim();
}

function region() {
  return $("region").value.trim();
}

function snippet(value) {
  const text = typeof value === "string" ? value : JSON.stringify(value);
  return text.length > 180 ? `${text.slice(0, 180)}…` : text;
}

function addLog(method, path, status, body) {
  const item = document.createElement("li");
  const ok = status >= 200 && status < 300;
  item.innerHTML = `
    <span class="${ok ? "ok" : "err"}">${status || "ERR"}</span>
    <span>${method}</span>
    <span class="meta">${path} — ${snippet(body)}</span>
  `;
  const log = $("log");
  log.prepend(item);
  while (log.children.length > LOG_LIMIT) {
    log.removeChild(log.lastChild);
  }
}

async function api(method, path, body, opts = {}) {
  const req = { method, headers: {} };
  if (body !== undefined) {
    req.headers["Content-Type"] = "application/json";
    req.body = JSON.stringify(body);
  }
  try {
    const res = await fetch(path, req);
    const text = await res.text();
    let data = text;
    try {
      data = text ? JSON.parse(text) : {};
    } catch {
      data = { error: text || "non-json response" };
    }
    if (!opts.quiet || !res.ok) {
      addLog(method, path, res.status, data);
    }
    return { ok: res.ok, status: res.status, data };
  } catch (err) {
    addLog(method, path, 0, { error: String(err) });
    return { ok: false, status: 0, data: { error: String(err) } };
  }
}

function renderRoster() {
  const tbody = $("roster").querySelector("tbody");
  tbody.innerHTML = SEED_PLAYERS.map((player) => {
    const st = state.statuses[player.id] || {};
    const status = st.status || "—";
    const queue = st.game_mode && st.region ? `${st.game_mode}:${st.region}` : "—";
    const party = st.party_id ? `<span class="match-id">${st.party_id.slice(0, 8)}</span>` : "—";
    const match = st.match_id
      ? `<span class="match-id">${st.match_id}</span>`
      : "—";
    const checked = state.selected.has(player.id) ? "checked" : "";
    const selected = state.selected.has(player.id) ? "selected" : "";
    const badgeClass = ["IDLE", "QUEUED", "MATCHED"].includes(status) ? status : "unknown";
    return `
      <tr data-id="${player.id}" class="${selected}">
        <td><input type="checkbox" ${checked} data-select="${player.id}"></td>
        <td>${player.username}</td>
        <td>${player.region}</td>
        <td>${player.latency_ms}ms</td>
        <td>${player.rating}</td>
        <td><span class="badge ${badgeClass}">${status}</span></td>
        <td>${queue}</td>
        <td>${party}</td>
        <td>${match}</td>
      </tr>
    `;
  }).join("");

  const counts = { IDLE: 0, QUEUED: 0, MATCHED: 0 };
  for (const player of SEED_PLAYERS) {
    const status = state.statuses[player.id]?.status;
    if (counts[status] !== undefined) counts[status] += 1;
  }
  $("status-counts").textContent =
    `IDLE ${counts.IDLE} · QUEUED ${counts.QUEUED} · MATCHED ${counts.MATCHED}`;
}

function renderMatch(match) {
  if (!match || !match.teams) {
    $("match-meta").textContent = "Queue 10 players to form a 5v5.";
    $("teams").querySelectorAll("ul").forEach((ul) => {
      ul.innerHTML = "";
    });
    return;
  }
  $("match-meta").textContent =
    `${match.id} · ${match.game_mode}:${match.region} · ${match.status}` +
    (match.quality_score !== undefined
      ? ` · quality ${match.quality_score} · spread ${match.rating_spread} · team Δ ${match.team_delta}`
      : "") +
    (match.avg_latency_ms !== undefined
      ? ` · ping avg ${match.avg_latency_ms}ms · ping Δ ${match.latency_spread}`
      : "");
  $("match-lookup").value = match.id;
  for (const team of match.teams) {
    const col = $("teams").children[team.team - 1];
    if (!col) continue;
    const heading = col.querySelector("h3");
    if (heading && team.avg_rating !== undefined) {
      heading.textContent = `Team ${team.team} (avg ${team.avg_rating})`;
    }
    const ul = col.querySelector("ul");
    if (!ul) continue;
    ul.innerHTML = (team.players || [])
      .map((p) => `<li><span>${p.username}</span><span>${p.rating_at_match}</span></li>`)
      .join("");
  }
}

function showLookup(result) {
  $("lookup-result").textContent = JSON.stringify(result, null, 2);
}

function selectedIds() {
  return SEED_PLAYERS.map((p) => p.id).filter((id) => state.selected.has(id));
}

async function joinPlayers(ids) {
  for (const player_id of ids) {
    await api("POST", "/matchmaking/join", {
      player_id,
      game_mode: gameMode(),
      region: region(),
    });
  }
  await refreshStatuses();
}

async function leavePlayers(ids) {
  for (const player_id of ids) {
    await api("POST", "/matchmaking/leave", { player_id });
  }
  await refreshStatuses();
}

let refreshSoonTimer = null;
function refreshSoon() {
  clearTimeout(refreshSoonTimer);
  refreshSoonTimer = setTimeout(refreshStatuses, 250);
}

async function refreshStatuses() {
  await Promise.all(
    SEED_PLAYERS.map(async (player) => {
      const res = await api("GET", `/matchmaking/status?player_id=${player.id}`, undefined, { quiet: true });
      if (res.ok) {
        state.statuses[player.id] = res.data;
      }
    }),
  );
  renderRoster();
  await maybeLoadMatch();
}

async function maybeLoadMatch() {
  const matched = Object.values(state.statuses).find((st) => st.status === "MATCHED" && st.match_id);
  if (!matched) return;
  if (matched.match_id === state.lastMatchId) return;
  const res = await api("GET", `/matches/${matched.match_id}`);
  if (res.ok) {
    state.lastMatchId = matched.match_id;
    renderMatch(res.data);
  }
}

async function checkHealth() {
  const el = $("health");
  const res = await api("GET", "/healthz", undefined, { quiet: true });
  const ok = res.ok && res.data.status === "ok";
  el.classList.toggle("ok", ok);
  el.classList.toggle("bad", !ok);
  $("health-label").textContent = ok ? "API ok" : "API down";
}

function setPolling(on) {
  clearInterval(state.pollTimer);
  state.pollTimer = null;
  if (on) {
    refreshStatuses();
    state.pollTimer = setInterval(refreshStatuses, POLL_MS);
  }
}

function bindEvents() {
  $("roster").addEventListener("click", (event) => {
    const row = event.target.closest("tr[data-id]");
    if (!row) return;
    const id = row.dataset.id;
    if (event.target.matches("input[type=checkbox]")) {
      if (event.target.checked) state.selected.add(id);
      else state.selected.delete(id);
      renderRoster();
      return;
    }
    state.selected.clear();
    state.selected.add(id);
    $("player-lookup").value = id;
    const seed = SEED_PLAYERS.find((p) => p.id === id);
    if (seed?.region) {
      $("region").value = seed.region;
    }
    if (state.statuses[id]?.match_id) {
      $("match-lookup").value = state.statuses[id].match_id;
    }
    renderRoster();
  });

  $("btn-select-all").onclick = () => {
    SEED_PLAYERS.forEach((p) => state.selected.add(p.id));
    renderRoster();
  };
  $("btn-select-none").onclick = () => {
    state.selected.clear();
    renderRoster();
  };
  $("btn-join").onclick = () => joinPlayers(selectedIds());
  $("btn-leave").onclick = () => leavePlayers(selectedIds());
  $("btn-queue-10").onclick = () => {
    $("region").value = "na";
    const ids = SEED_PLAYERS.slice(0, 10).map((p) => p.id);
    state.selected = new Set(ids);
    renderRoster();
    joinPlayers(ids).then(() => {
      state.selected.clear();
      renderRoster();
    });
  };
  $("btn-demo-ping").onclick = () => {
    $("region").value = "na";
    const low = SEED_PLAYERS.slice(0, 5).map((p) => p.id);
    const high = SEED_PLAYERS.slice(10, 15).map((p) => p.id);
    const ids = low.concat(high);
    state.selected = new Set(ids);
    renderRoster();
    joinPlayers(ids).then(() => {
      state.selected.clear();
      renderRoster();
    });
  };
  $("btn-refresh").onclick = () => {
    checkHealth();
    refreshStatuses();
  };
  $("poll-toggle").onchange = (event) => setPolling(event.target.checked);
  $("btn-clear-log").onclick = () => {
    $("log").innerHTML = "";
  };

  $("btn-get-player").onclick = async () => {
    const id = $("player-lookup").value.trim();
    const res = await api("GET", `/players/${id}`);
    showLookup({ status: res.status, body: res.data });
  };
  $("btn-get-status").onclick = async () => {
    const id = $("player-lookup").value.trim();
    const res = await api("GET", `/matchmaking/status?player_id=${id}`);
    showLookup({ status: res.status, body: res.data });
  };
  $("btn-unknown").onclick = async () => {
    const id = "00000000-0000-4000-8000-000000000099";
    $("player-lookup").value = id;
    const res = await api("GET", `/players/${id}`);
    showLookup({ status: res.status, body: res.data });
  };
  $("btn-get-match").onclick = async () => {
    const id = $("match-lookup").value.trim();
    const res = await api("GET", `/matches/${id}`);
    showLookup({ status: res.status, body: res.data });
    if (res.ok) {
      state.lastMatchId = id;
      renderMatch(res.data);
    }
  };

  $("btn-create-party").onclick = async () => {
    const ids = selectedIds();
    if (!ids.length) return;
    const res = await api("POST", "/parties", { leader_id: ids[0] });
    showParty(res);
  };
  $("btn-add-members").onclick = async () => {
    if (!state.party?.id) return;
    for (const id of selectedIds()) {
      if (id === state.party.leader_id) continue;
      const res = await api("POST", `/parties/${state.party.id}/members`, { player_id: id });
      showParty(res);
    }
  };
  $("btn-queue-party").onclick = async () => {
    if (!state.party?.leader_id) return;
    await api("POST", "/matchmaking/join", {
      player_id: state.party.leader_id,
      game_mode: gameMode(),
      region: region(),
    });
    await refreshStatuses();
  };
  $("btn-disband-party").onclick = async () => {
    if (!state.party?.id) return;
    const res = await api("POST", `/parties/${state.party.id}/disband`, {
      leader_id: state.party.leader_id,
    });
    if (res.ok) {
      state.party = null;
      $("party-result").textContent = JSON.stringify(res.data, null, 2);
    } else {
      showParty(res);
    }
  };
  $("btn-demo-party").onclick = async () => {
    $("region").value = "na";
    const leader = SEED_PLAYERS[0].id;
    const members = SEED_PLAYERS.slice(1, 3).map((p) => p.id);
    const solos = SEED_PLAYERS.slice(3, 10).map((p) => p.id);
    let res = await api("POST", "/parties", { leader_id: leader });
    showParty(res);
    if (!res.ok) return;
    for (const id of members) {
      res = await api("POST", `/parties/${state.party.id}/members`, { player_id: id });
      showParty(res);
    }
    await api("POST", "/matchmaking/join", {
      player_id: leader,
      game_mode: gameMode(),
      region: region(),
    });
    await joinPlayers(solos);
  };
}

function showParty(res) {
  $("party-result").textContent = JSON.stringify({ status: res.status, body: res.data }, null, 2);
  if (res.ok && res.data?.id) {
    state.party = res.data;
  }
}

function wsURL(playerId) {
  const proto = location.protocol === "https:" ? "wss" : "ws";
  return `${proto}://${location.host}/ws/matchmaking?player_id=${playerId}`;
}

function updateWsBadge() {
  const el = $("ws-health");
  const n = state.wsCount;
  el.classList.toggle("ok", n > 0);
  el.classList.toggle("bad", n === 0);
  $("ws-label").textContent = `WS ${n}/${SEED_PLAYERS.length}`;
}

function connectSocket(playerId) {
  if (state.sockets[playerId] && state.sockets[playerId].readyState <= 1) {
    return;
  }
  const ws = new WebSocket(wsURL(playerId));
  state.sockets[playerId] = ws;
  ws.onopen = () => {
    state.wsCount = Object.values(state.sockets).filter((s) => s.readyState === 1).length;
    updateWsBadge();
  };
  ws.onmessage = (ev) => {
    let data = ev.data;
    try {
      data = JSON.parse(ev.data);
    } catch {
      data = { raw: ev.data };
    }
    addLog("WS", data.type || "event", 200, data);
    if (data.type === "MATCH_FOUND" && data.match_id && data.match_id !== state.lastMatchId) {
      if (data.teams) {
        state.lastMatchId = data.match_id;
        renderMatch({
          id: data.match_id,
          game_mode: data.game_mode,
          region: data.region,
          status: "MATCHED",
          quality_score: data.quality_score,
          avg_latency_ms: data.avg_latency_ms,
          latency_spread: data.latency_spread,
          teams: data.teams,
        });
      }
      api("GET", `/matches/${data.match_id}`).then((res) => {
        if (res.ok) {
          state.lastMatchId = data.match_id;
          renderMatch(res.data);
        }
      });
      refreshSoon();
    }
    if (data.type === "QUEUE_JOINED" || data.type === "QUEUE_UPDATED") {
      refreshSoon();
    }
  };
  ws.onclose = () => {
    state.wsCount = Object.values(state.sockets).filter((s) => s.readyState === 1).length;
    updateWsBadge();
    setTimeout(() => connectSocket(playerId), 2000);
  };
}

function connectAllSockets() {
  SEED_PLAYERS.forEach((p) => connectSocket(p.id));
}

function start() {
  bindEvents();
  renderRoster();
  renderMatch(null);
  checkHealth();
  connectAllSockets();
  setPolling($("poll-toggle").checked);
  state.healthTimer = setInterval(checkHealth, HEALTH_MS);
}

start();
