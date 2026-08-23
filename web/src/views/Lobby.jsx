import { rankFor } from "../data/roster.js";
import { PartyRail } from "../components/PartyRail.jsx";
import { FriendsPanel } from "../components/FriendsPanel.jsx";
import { AgentPortrait } from "../components/AgentCard.jsx";

export function Lobby({
  me,
  party,
  statuses,
  busy,
  partyReady,
  searching,
  onInvite,
  onKick,
  onFindMatch,
  onSwitch,
}) {
  const rank = rankFor(me.rating);
  const canQueue = partyReady && !busy && !searching;

  return (
    <div className="lobby-view">
      <header className="lobby-top">
        <div className="brand">
          <span className="logo-mark">BE</span>
          <div>
            <strong>BEMATCH</strong>
            <p>Competitive matchmaking</p>
          </div>
        </div>
        <div className="mode-chip">
          <span className="mode-dot" />
          Ranked 5v5
          <em>{me.region.toUpperCase()}</em>
        </div>
        <button type="button" className="identity-chip" onClick={onSwitch}>
          <AgentPortrait agent={me} size="xs" />
          <span>
            <strong>{me.name}</strong>
            <small>
              {rank.label} · {me.rating} MMR
            </small>
          </span>
          Switch
        </button>
      </header>

      <div className="lobby-body">
        <PartyRail me={me} party={party} onKick={onKick} disabled={busy || searching} />

        <section className="play-well">
          <p className="play-kicker">Ready when you are</p>
          <h1>Find Match</h1>
          <p className="play-copy">
            Queue as a party of {(party?.members || [me]).length}. The live pool fills remaining seats in your region.
          </p>
          <button type="button" className="find-btn" disabled={!canQueue} onClick={onFindMatch}>
            <span className="find-ring" />
            <span className="find-label">Find Match</span>
          </button>
          {!partyReady && <p className="play-hint">Preparing party…</p>}
        </section>

        <FriendsPanel
          me={me}
          party={party}
          statuses={statuses}
          onInvite={onInvite}
          disabled={busy || searching || !party}
        />
      </div>
    </div>
  );
}
