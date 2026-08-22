export const GAME_MODE = "ranked_5v5";
export const PARTY_SIZE = 5;
export const MATCH_SIZE = 10;
export const HIGH_PING_MS = 100;

const SEED = "00000000-0000-4000-8000-";

function id(n) {
  return `${SEED}${String(n).padStart(12, "0")}`;
}

export const ROSTER = [
  { id: id(1),  username: "player01", name: "VEX",    role: "Duelist",  rating: 800,  region: "na", latency_ms: 25 },
  { id: id(2),  username: "player02", name: "NYX",    role: "Phantom",  rating: 860,  region: "na", latency_ms: 27 },
  { id: id(3),  username: "player03", name: "KAEL",   role: "Striker",  rating: 920,  region: "na", latency_ms: 29 },
  { id: id(4),  username: "player04", name: "ORYX",   role: "Warden",   rating: 980,  region: "na", latency_ms: 31 },
  { id: id(5),  username: "player05", name: "LUMEN",  role: "Sentinel", rating: 1040, region: "na", latency_ms: 33 },
  { id: id(6),  username: "player06", name: "SHADE",  role: "Ghost",    rating: 1100, region: "na", latency_ms: 35 },
  { id: id(7),  username: "player07", name: "ION",    role: "Breaker",  rating: 1160, region: "na", latency_ms: 37 },
  { id: id(8),  username: "player08", name: "VESPER", role: "Controller", rating: 1220, region: "na", latency_ms: 39 },
  { id: id(9),  username: "player09", name: "DRIFT",  role: "Scout",    rating: 1280, region: "na", latency_ms: 41 },
  { id: id(10), username: "player10", name: "HEX",    role: "Initiator", rating: 1340, region: "na", latency_ms: 43 },
  { id: id(11), username: "player11", name: "WRAITH", role: "Duelist",  rating: 800,  region: "na", latency_ms: 150 },
  { id: id(12), username: "player12", name: "ECHO",   role: "Phantom",  rating: 860,  region: "na", latency_ms: 157 },
  { id: id(13), username: "player13", name: "FROST",  role: "Warden",   rating: 920,  region: "na", latency_ms: 164 },
  { id: id(14), username: "player14", name: "BOLT",   role: "Striker",  rating: 980,  region: "na", latency_ms: 171 },
  { id: id(15), username: "player15", name: "ASTRA",  role: "Controller", rating: 1040, region: "na", latency_ms: 178 },
  { id: id(16), username: "player16", name: "NOVA",   role: "Duelist",  rating: 800,  region: "eu", latency_ms: 30 },
  { id: id(17), username: "player17", name: "KIRO",   role: "Scout",    rating: 860,  region: "eu", latency_ms: 35 },
  { id: id(18), username: "player18", name: "MARA",   role: "Sentinel", rating: 920,  region: "eu", latency_ms: 40 },
  { id: id(19), username: "player19", name: "QUILL",  role: "Initiator", rating: 980,  region: "eu", latency_ms: 45 },
  { id: id(20), username: "player20", name: "ROOK",   role: "Warden",   rating: 1040, region: "eu", latency_ms: 50 },
  { id: id(21), username: "player21", name: "LYNX",   role: "Phantom",  rating: 860,  region: "eu", latency_ms: 33 },
  { id: id(22), username: "player22", name: "PIKE",   role: "Breaker",  rating: 920,  region: "eu", latency_ms: 37 },
  { id: id(23), username: "player23", name: "SOL",    role: "Striker",  rating: 980,  region: "eu", latency_ms: 41 },
  { id: id(24), username: "player24", name: "IRIS",   role: "Ghost",    rating: 1040, region: "eu", latency_ms: 46 },
  { id: id(25), username: "player25", name: "DUSK",   role: "Controller", rating: 1100, region: "eu", latency_ms: 52 },
];

export const ROSTER_BY_ID = Object.fromEntries(ROSTER.map((p) => [p.id, p]));

export function getAgent(id) {
  return ROSTER_BY_ID[id] || null;
}

export function displayName(id, fallback = "Unknown") {
  return getAgent(id)?.name || fallback;
}

export function rankFor(rating) {
  if (rating >= 1250) return { id: "diamond", label: "Diamond" };
  if (rating >= 1100) return { id: "platinum", label: "Platinum" };
  if (rating >= 900) return { id: "gold", label: "Gold" };
  return { id: "silver", label: "Silver" };
}

export function pingBand(latencyMs) {
  return latencyMs >= HIGH_PING_MS ? "high" : "low";
}

export function pingClass(latencyMs) {
  if (latencyMs >= HIGH_PING_MS) return "bad";
  if (latencyMs >= 50) return "ok";
  return "good";
}

export function hueFor(name) {
  let h = 0;
  for (let i = 0; i < name.length; i += 1) h = (h * 31 + name.charCodeAt(i)) % 360;
  return h;
}
