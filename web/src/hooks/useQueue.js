import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, matches, matchmaking } from "../api/client.js";
import { connectMatchmaking } from "../api/ws.js";
import { GAME_MODE, MATCH_SIZE, ROSTER } from "../data/roster.js";
import { pickFillers } from "../lib/fill.js";

async function leaveFillers(ids) {
  if (!ids?.length) return;
  await Promise.allSettled(ids.map((id) => matchmaking.leave(id)));
}

export function useQueue(me, party, { refreshStatuses, onError, onMatch } = {}) {
  const [searching, setSearching] = useState(false);
  const [startedAt, setStartedAt] = useState(0);
  const [queueSize, setQueueSize] = useState(0);
  const [fillers, setFillers] = useState([]);

  const fillersRef = useRef([]);
  const pendingAcceptRef = useRef([]);
  const searchingRef = useRef(false);
  const onErrorRef = useRef(onError);
  const onMatchRef = useRef(onMatch);
  const refreshRef = useRef(refreshStatuses);
  const partyRef = useRef(party);

  onErrorRef.current = onError;
  onMatchRef.current = onMatch;
  refreshRef.current = refreshStatuses;
  partyRef.current = party;

  useEffect(() => {
    fillersRef.current = fillers;
  }, [fillers]);

  useEffect(() => {
    searchingRef.current = searching;
  }, [searching]);

  const autoAccept = async (matchId, ids) => {
    if (!matchId || !ids?.length) return;
    await Promise.allSettled(ids.map((id) => matches.accept(matchId, id)));
  };

  const rememberAutoAccept = (ids) => {
    pendingAcceptRef.current = [...new Set((ids || []).filter(Boolean))];
  };

  const cancel = useCallback(async () => {
    const extra = fillersRef.current;
    searchingRef.current = false;
    setSearching(false);
    setQueueSize(0);
    setFillers([]);
    fillersRef.current = [];
    if (me) {
      try {
        await matchmaking.leave(me.id);
      } catch (err) {
        if (!(err instanceof ApiError && err.status === 409)) {
          onErrorRef.current?.(err.message || "could not leave queue");
        }
      }
    }
    await leaveFillers(extra);
  }, [me]);

  const findMatch = useCallback(async () => {
    if (!me || searchingRef.current) return;
    searchingRef.current = true;
    setSearching(true);
    setStartedAt(Date.now());
    setQueueSize(1);

    try {
      await matchmaking.join(me.id, GAME_MODE, me.region);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        try {
          const status = await matchmaking.status(me.id);
          if (status.status === "MATCHED" && status.match_id) {
            searchingRef.current = false;
            setSearching(false);
            const match = await matches.get(status.match_id);
            onMatchRef.current?.(match);
            return;
          }
          if (status.status !== "QUEUED" && status.status !== "CLAIMED") {
            searchingRef.current = false;
            setSearching(false);
            onErrorRef.current?.(err.message);
            return;
          }
        } catch {
          searchingRef.current = false;
          setSearching(false);
          onErrorRef.current?.(err.message);
          return;
        }
      } else {
        searchingRef.current = false;
        setSearching(false);
        onErrorRef.current?.(err.message || "could not join queue");
        return;
      }
    }

    const latest = (await refreshRef.current?.()) || {};
    const occupied = (partyRef.current?.members || []).map((member) => member.player_id);
    const chosen = pickFillers(me, occupied, latest, ROSTER, MATCH_SIZE);
    const seated = new Set(occupied);
    seated.add(me.id);
    if (seated.size + chosen.length < MATCH_SIZE) {
      onErrorRef.current?.("Not enough idle agents in this region to form a match.");
    }

    const joined = [];
    for (const filler of chosen) {
      if (!searchingRef.current) break;
      try {
        await matchmaking.join(filler.id, GAME_MODE, filler.region);
        joined.push(filler.id);
      } catch {
        /* skip busy seeds */
      }
    }
    setFillers(joined);
    fillersRef.current = joined;
  }, [me]);

  useEffect(() => {
    if (!me) return undefined;
    return connectMatchmaking(me.id, {
      onEvent: async (event) => {
        if (event.type === "QUEUE_UPDATED" && typeof event.queue_size === "number") {
          setQueueSize(event.queue_size);
        }
        if (event.type === "QUEUE_JOINED" && event.player_id === me.id) {
          setSearching(true);
          searchingRef.current = true;
          setStartedAt((prev) => prev || Date.now());
        }
        if (event.type === "MATCH_FOUND" && event.match_id) {
          searchingRef.current = false;
          setSearching(false);
          const extra = fillersRef.current.slice();
          const partyIds = (partyRef.current?.members || [])
            .map((member) => member.player_id)
            .filter((id) => id && id !== me.id);
          rememberAutoAccept([...extra, ...partyIds]);
          setFillers([]);
          fillersRef.current = [];
          try {
            const match = await matches.get(event.match_id);
            onMatchRef.current?.(match);
            if (match.status === "READY") {
              await autoAccept(event.match_id, pendingAcceptRef.current);
              pendingAcceptRef.current = [];
            }
          } catch {
            onMatchRef.current?.({
              id: event.match_id,
              game_mode: event.game_mode,
              region: event.region,
              status: "MATCHED",
              quality_score: event.quality_score,
              avg_latency_ms: event.avg_latency_ms,
              latency_spread: event.latency_spread,
              teams: (event.teams || []).map((team) => ({
                team: team.team,
                players: team.players || [],
              })),
            });
          }
        }
        if (event.type === "SERVER_READY" && event.match_id) {
          const pending = pendingAcceptRef.current;
          pendingAcceptRef.current = [];
          await autoAccept(event.match_id, pending);
          try {
            const match = await matches.get(event.match_id);
            onMatchRef.current?.(match);
          } catch {
            /* status poll fills in */
          }
        }
        if ((event.type === "MATCH_CANCELLED" || event.type === "REQUEUED") && event.match_id) {
          searchingRef.current = false;
          setSearching(false);
          try {
            const match = await matches.get(event.match_id);
            onMatchRef.current?.(match);
          } catch {
            onMatchRef.current?.(null);
          }
        }
        if (event.type === "MATCH_COMPLETED" && event.match_id) {
          try {
            const match = await matches.get(event.match_id);
            onMatchRef.current?.(match);
          } catch {
            /* keep current board */
          }
        }
      },
    });
  }, [me]);

  useEffect(() => {
    if (!me || !searching) return undefined;
    let cancelled = false;
    const poll = async () => {
      try {
        const status = await matchmaking.status(me.id);
        if (cancelled) return;
        if (status.status === "MATCHED" && status.match_id) {
          searchingRef.current = false;
          setSearching(false);
          const extra = fillersRef.current.slice();
          const partyIds = (partyRef.current?.members || [])
            .map((member) => member.player_id)
            .filter((id) => id && id !== me.id);
          rememberAutoAccept([...extra, ...partyIds]);
          setFillers([]);
          fillersRef.current = [];
          const match = await matches.get(status.match_id);
          if (!cancelled) onMatchRef.current?.(match);
          if (match.status === "READY") {
            await autoAccept(status.match_id, pendingAcceptRef.current);
            pendingAcceptRef.current = [];
          }
        }
      } catch {
        /* keep overlay */
      }
    };
    poll();
    const timer = window.setInterval(poll, 1000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [me, searching]);

  return { searching, startedAt, queueSize, findMatch, cancel };
}
