import http from "k6/http";
import { check, sleep } from "k6";

export const options = {
  stages: [
    { duration: "20s", target: 100 },
    { duration: "30s", target: 100 },
    { duration: "20s", target: 1000 },
    { duration: "30s", target: 1000 },
    { duration: "15s", target: 0 },
  ],
  thresholds: {
    http_req_failed: ["rate<0.05"],
    http_req_duration: ["p(95)<500"],
  },
};

const BASE = __ENV.BASE_URL || "http://api:8080";

function playerID(n) {
  return `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
}

export default function () {
  const n = 1001 + ((__VU - 1) % 1200);
  const id = playerID(n);
  const region = n <= 2000 ? "na" : "eu";
  const headers = { "Content-Type": "application/json" };
  const body = JSON.stringify({
    player_id: id,
    game_mode: "ranked_5v5",
    region,
  });

  const join = http.post(`${BASE}/matchmaking/join`, body, { headers });
  check(join, {
    "join ok": (r) => r.status === 200 || r.status === 409,
  });

  sleep(2);

  const status = http.get(`${BASE}/matchmaking/status?player_id=${id}`);
  check(status, { "status 200": (r) => r.status === 200 });
  let occupancy = "";
  try {
    occupancy = status.json("status") || "";
  } catch (e) {
    occupancy = "";
  }

  if (occupancy === "QUEUED") {
    http.post(`${BASE}/matchmaking/leave`, JSON.stringify({ player_id: id }), { headers });
  } else if (occupancy === "MATCHED") {
    http.post(`${BASE}/matchmaking/return`, JSON.stringify({ player_id: id }), { headers });
  } else if (occupancy === "CLAIMED") {
    sleep(6);
    http.post(`${BASE}/matchmaking/leave`, JSON.stringify({ player_id: id }), { headers });
  }

  sleep(0.2);
}
