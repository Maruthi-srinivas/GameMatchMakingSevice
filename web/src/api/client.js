export class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
    this.name = "ApiError";
  }
}

export async function api(method, path, body) {
  const req = { method, headers: {} };
  if (body !== undefined) {
    req.headers["Content-Type"] = "application/json";
    req.body = JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch(path, req);
  } catch {
    throw new ApiError(0, "network error");
  }
  const text = await res.text();
  let data = {};
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    data = { error: text };
  }
  if (!res.ok) {
    throw new ApiError(res.status, data.error || res.statusText || "request failed");
  }
  return data;
}

export const matchmaking = {
  join: (playerId, gameMode, region) =>
    api("POST", "/matchmaking/join", { player_id: playerId, game_mode: gameMode, region }),
  leave: (playerId) => api("POST", "/matchmaking/leave", { player_id: playerId }),
  status: (playerId) => api("GET", `/matchmaking/status?player_id=${encodeURIComponent(playerId)}`),
  returnToLobby: (playerId) => api("POST", "/matchmaking/return", { player_id: playerId }),
};

export const players = {
  get: (playerId) => api("GET", `/players/${playerId}`),
};

export const matches = {
  get: (matchId) => api("GET", `/matches/${matchId}`),
  accept: (matchId, playerId) => api("POST", `/matches/${matchId}/accept`, { player_id: playerId }),
  cancel: (matchId, playerId) => api("POST", `/matches/${matchId}/cancel`, { player_id: playerId }),
  complete: (matchId, winnerTeam) =>
    api("POST", `/matches/${matchId}/complete`, winnerTeam ? { winner_team: winnerTeam } : {}),
};

export const parties = {
  create: (leaderId) => api("POST", "/parties", { leader_id: leaderId }),
  get: (partyId) => api("GET", `/parties/${partyId}`),
  addMember: (partyId, playerId) =>
    api("POST", `/parties/${partyId}/members`, { player_id: playerId }),
  removeMember: (partyId, playerId, actorId) =>
    api("DELETE", `/parties/${partyId}/members/${playerId}?actor_id=${encodeURIComponent(actorId)}`),
  disband: (partyId, leaderId) =>
    api("POST", `/parties/${partyId}/disband`, { leader_id: leaderId }),
};
