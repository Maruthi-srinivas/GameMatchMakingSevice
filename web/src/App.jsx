import { useCallback, useEffect, useState } from "react";
import { ApiError, matches, matchmaking } from "./api/client.js";
import { getAgent } from "./data/roster.js";
import { useParty } from "./hooks/useParty.js";
import { useQueue } from "./hooks/useQueue.js";
import { useRosterStatus } from "./hooks/useRosterStatus.js";
import { QueueOverlay } from "./components/QueueOverlay.jsx";
import { Lobby } from "./views/Lobby.jsx";
import { MatchFound } from "./views/MatchFound.jsx";
import { PlayerSelect } from "./views/PlayerSelect.jsx";

const SESSION_KEY = "bematch.me";

export default function App() {
  const [me, setMe] = useState(null);
  const [match, setMatch] = useState(null);
  const [toast, setToast] = useState(null);
  const [booted, setBooted] = useState(false);
  const [returning, setReturning] = useState(false);
  const [accepting, setAccepting] = useState(false);

  const showError = useCallback((text) => {
    if (!text) return;
    setToast({ text, id: Date.now() });
  }, []);

  useEffect(() => {
    if (!toast) return undefined;
    const timer = window.setTimeout(() => setToast(null), 4200);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const { statuses, refresh } = useRosterStatus(true);
  const { party, busy, ready: partyReady, invite, kick } = useParty(match ? null : me, { onError: showError });
  const { searching, startedAt, queueSize, findMatch, cancel } = useQueue(match ? null : me, party, {
    refreshStatuses: refresh,
    onError: showError,
    onMatch: setMatch,
  });

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const id = sessionStorage.getItem(SESSION_KEY);
      const agent = id ? getAgent(id) : null;
      if (!agent) {
        if (!cancelled) setBooted(true);
        return;
      }
      try {
        const status = await matchmaking.status(agent.id);
        if (cancelled) return;
        if (status.status === "MATCHED" && status.match_id) {
          const found = await matches.get(status.match_id);
          if (!cancelled) {
            setMe(agent);
            setMatch(found);
          }
        } else if (status.status === "CLAIMED") {
          if (!cancelled) setMe(agent);
        } else if (status.status === "QUEUED") {
          await matchmaking.leave(agent.id).catch(() => {});
          if (!cancelled) setMe(agent);
        } else {
          setMe(agent);
        }
      } catch {
        if (!cancelled) setMe(agent);
      } finally {
        if (!cancelled) setBooted(true);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (!match?.id) return undefined;
    const terminal = match.status === "COMPLETED" || match.status === "CANCELLED";
    let stopped = false;
    const poll = async () => {
      try {
        const next = await matches.get(match.id);
        if (!stopped) setMatch(next);
      } catch {
        /* keep board */
      }
    };
    poll();
    if (terminal) return undefined;
    const timer = window.setInterval(poll, 800);
    return () => {
      stopped = true;
      window.clearInterval(timer);
    };
  }, [match?.id, match?.status]);

  const selectAgent = (agent) => {
    sessionStorage.setItem(SESSION_KEY, agent.id);
    setMatch(null);
    setMe(agent);
  };

  const backToRoster = () => {
    sessionStorage.removeItem(SESSION_KEY);
    setMatch(null);
    setMe(null);
  };

  const returnToLobby = async () => {
    if (!me || returning) return;
    setReturning(true);
    try {
      await matchmaking.returnToLobby(me.id);
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 409)) {
        showError(err.message || "could not return to lobby");
        setReturning(false);
        return;
      }
    }
    setMatch(null);
    await refresh();
    setReturning(false);
  };

  const acceptMatch = async () => {
    if (!me || !match?.id || accepting) return;
    setAccepting(true);
    try {
      const next = await matches.accept(match.id, me.id);
      setMatch(next);
    } catch (err) {
      showError(err.message || "could not ready up");
    } finally {
      setAccepting(false);
    }
  };

  const cancelMatch = async () => {
    if (!me || !match?.id || returning) return;
    setReturning(true);
    try {
      const next = await matches.cancel(match.id, me.id);
      setMatch(next);
      await refresh();
    } catch (err) {
      showError(err.message || "could not cancel match");
    } finally {
      setReturning(false);
    }
  };

  const switchAgent = async () => {
    if (searching) await cancel();
    backToRoster();
  };

  if (!booted) {
    return (
      <div className="boot">
        <span className="logo-mark">BE</span>
        <p>Syncing roster…</p>
      </div>
    );
  }

  return (
    <div className="app-shell">
      <div className="app-glow" />
      {toast && (
        <div className="toast" role="status">
          {toast.text}
        </div>
      )}
      {match ? (
        <MatchFound
          me={me}
          match={match}
          returning={returning}
          accepting={accepting}
          onReturn={returnToLobby}
          onAccept={acceptMatch}
          onCancel={cancelMatch}
        />
      ) : me ? (
        <>
          <Lobby
            me={me}
            party={party}
            statuses={statuses}
            busy={busy}
            partyReady={partyReady}
            searching={searching}
            onInvite={invite}
            onKick={kick}
            onFindMatch={findMatch}
            onSwitch={switchAgent}
          />
          {searching && <QueueOverlay startedAt={startedAt} queueSize={queueSize} onCancel={cancel} />}
        </>
      ) : (
        <PlayerSelect statuses={statuses} onSelect={selectAgent} />
      )}
    </div>
  );
}
