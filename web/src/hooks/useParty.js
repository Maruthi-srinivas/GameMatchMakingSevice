import { useCallback, useEffect, useRef, useState } from "react";
import { parties } from "../api/client.js";
import { PARTY_SIZE } from "../data/roster.js";

export function useParty(me, { onError } = {}) {
  const [party, setParty] = useState(null);
  const [busy, setBusy] = useState(false);
  const [ready, setReady] = useState(false);
  const onErrorRef = useRef(onError);
  onErrorRef.current = onError;

  useEffect(() => {
    if (!me) {
      setParty(null);
      setReady(true);
      return undefined;
    }

    const state = { id: null, cancelled: false };
    setParty(null);
    setReady(false);

    (async () => {
      try {
        const created = await parties.create(me.id);
        state.id = created.id;
        if (state.cancelled) {
          await parties.disband(created.id, me.id).catch(() => {});
          return;
        }
        setParty(created);
      } catch (err) {
        if (!state.cancelled) {
          onErrorRef.current?.(err.message || "could not create party");
        }
      } finally {
        if (!state.cancelled) setReady(true);
      }
    })();

    return () => {
      state.cancelled = true;
      if (state.id) {
        parties.disband(state.id, me.id).catch(() => {});
      }
      setParty(null);
    };
  }, [me]);

  const invite = useCallback(
    async (playerId) => {
      if (!party || !me) return;
      if ((party.members || []).length >= PARTY_SIZE) {
        onErrorRef.current?.("party is full");
        return;
      }
      setBusy(true);
      try {
        const next = await parties.addMember(party.id, playerId);
        setParty(next);
      } catch (err) {
        onErrorRef.current?.(err.message || "invite failed");
      } finally {
        setBusy(false);
      }
    },
    [party, me],
  );

  const kick = useCallback(
    async (playerId) => {
      if (!party || !me) return;
      setBusy(true);
      try {
        const next = await parties.removeMember(party.id, playerId, me.id);
        if (next.status === "DISBANDED") setParty(null);
        else setParty(next);
      } catch (err) {
        onErrorRef.current?.(err.message || "could not remove player");
      } finally {
        setBusy(false);
      }
    },
    [party, me],
  );

  return { party, busy, ready, invite, kick };
}
