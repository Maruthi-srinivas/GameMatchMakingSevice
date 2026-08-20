const POLL_MS = 1000;
const HEALTH_MS = 4000;
const LOG_LIMIT = 60;

const SEED_PLAYERS = Array.from({ length: 20 }, (_, i) => {
  const n = i + 1;
  return {
    id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`,
    username: `player${String(n).padStart(2, "0")}`,
    rating: 800 + i * 60,
  };
});

const state = {
  selected: new Set(),
  statuses: {},
  lastMatchId: "",
  pollTimer: null,
  healthTimer: null,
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
        <td>${player.rating}</td>
        <td><span class="badge ${badgeClass}">${status}</span></td>
        <td>${queue}</td>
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
    `${match.id} · ${match.game_mode}:${match.region} · ${match.status}`;
  $("match-lookup").value = match.id;
  for (const team of match.teams) {
    const ul = $("teams").children[team.team - 1]?.querySelector("ul");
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
    const ids = SEED_PLAYERS.slice(0, 10).map((p) => p.id);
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
}

function start() {
  bindEvents();
  renderRoster();
  renderMatch(null);
  checkHealth();
  setPolling($("poll-toggle").checked);
  state.healthTimer = setInterval(checkHealth, HEALTH_MS);
}

start();
