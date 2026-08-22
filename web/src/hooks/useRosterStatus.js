import { useCallback, useEffect, useState } from "react";
import { matchmaking } from "../api/client.js";
import { ROSTER } from "../data/roster.js";

const POLL_MS = 2000;

export function useRosterStatus(enabled = true) {
  const [statuses, setStatuses] = useState({});

  const refresh = useCallback(async () => {
    const entries = await Promise.all(
      ROSTER.map(async (player) => {
        try {
          const status = await matchmaking.status(player.id);
          return [player.id, status];
        } catch {
          return [player.id, { player_id: player.id, status: "UNKNOWN" }];
        }
      }),
    );
    setStatuses(Object.fromEntries(entries));
    return Object.fromEntries(entries);
  }, []);

  useEffect(() => {
    if (!enabled) return undefined;
    refresh();
    const timer = window.setInterval(refresh, POLL_MS);
    return () => window.clearInterval(timer);
  }, [enabled, refresh]);

  return { statuses, refresh };
}
