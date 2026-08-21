import { MATCH_SIZE, pingBand } from "../data/roster.js";

export function pickFillers(me, occupiedIds, statuses, roster, needed = MATCH_SIZE) {
  const taken = new Set(occupiedIds);
  taken.add(me.id);
  const seats = Math.max(0, needed - taken.size);
  if (seats === 0) return [];

  const band = pingBand(me.latency_ms);

  const idleSameRegion = roster.filter((player) => {
    if (taken.has(player.id)) return false;
    if (player.region !== me.region) return false;
    const status = statuses[player.id]?.status;
    return !status || status === "IDLE";
  });

  idleSameRegion.sort((a, b) => {
    const score = (player) => {
      const ratingGap = Math.abs(player.rating - me.rating);
      const pingGap = Math.abs(player.latency_ms - me.latency_ms);
      const bandPenalty = pingBand(player.latency_ms) === band ? 0 : 10_000;
      return bandPenalty + ratingGap * 10 + pingGap;
    };
    return score(a) - score(b);
  });

  return idleSameRegion.slice(0, seats);
}
