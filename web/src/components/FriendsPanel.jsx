import { pingClass, rankFor, ROSTER } from "../data/roster.js";
import { AgentPortrait } from "./AgentCard.jsx";

export function FriendsPanel({ me, party, statuses, onInvite, disabled }) {
  const memberIds = new Set((party?.members || []).map((m) => m.player_id));
  const friends = ROSTER.filter((p) => p.id !== me.id);

  return (
    <aside className="friends-panel">
      <div className="panel-title">
        <h2>Roster</h2>
        <span>{friends.length} agents</span>
      </div>
      <ul className="friends-list">
        {friends.map((agent) => {
          const status = statuses[agent.id]?.status || "IDLE";
          const inParty = memberIds.has(agent.id);
          const otherRegion = agent.region !== me.region;
          const busy = status !== "IDLE";
          const canInvite = !disabled && !inParty && !otherRegion && !busy;
          const rank = rankFor(agent.rating);
          const ping = pingClass(agent.latency_ms);
          return (
            <li key={agent.id} className={`friend-row ${inParty ? "in-party" : ""}`}>
              <AgentPortrait agent={agent} size="xs" />
              <div className="friend-copy">
                <strong>{agent.name}</strong>
                <span>
                  {agent.region.toUpperCase()} · {rank.label} ·{" "}
                  <em className={`ping ping-${ping}`}>{agent.latency_ms}ms</em>
                </span>
              </div>
              {inParty ? (
                <span className="friend-state">In party</span>
              ) : otherRegion ? (
                <span className="friend-state muted">Other region</span>
              ) : busy ? (
                <span className="friend-state muted">{status}</span>
              ) : (
                <button type="button" className="invite-btn" disabled={!canInvite} onClick={() => onInvite(agent.id)}>
                  Invite
                </button>
              )}
            </li>
          );
        })}
      </ul>
    </aside>
  );
}
