import { getAgent, PARTY_SIZE } from "../data/roster.js";
import { AgentPortrait } from "./AgentCard.jsx";

export function PartyRail({ me, party, onKick, disabled }) {
  const members = party?.members || [{ player_id: me.id, leader: true }];
  const slots = Array.from({ length: PARTY_SIZE }, (_, index) => members[index] || null);

  return (
    <aside className="party-rail">
      <div className="rail-label">Party</div>
      {slots.map((slot, index) => {
        if (!slot) {
          return (
            <div key={`empty-${index}`} className="party-slot is-empty">
              <div className="slot-diamond">
                <span>+</span>
              </div>
              <p>Open</p>
            </div>
          );
        }
        const agent = getAgent(slot.player_id) || {
          id: slot.player_id,
          name: slot.username || "Agent",
          role: "Squad",
        };
        const isYou = slot.player_id === me.id;
        const isLeader = slot.leader || slot.player_id === party?.leader_id;
        return (
          <div key={slot.player_id} className={`party-slot ${isYou ? "is-you" : ""}`}>
            <div className="slot-diamond">
              <AgentPortrait agent={agent} size="sm" />
            </div>
            <div className="slot-copy">
              <strong>{agent.name}</strong>
              <span>{isLeader ? "Leader" : "Member"}</span>
            </div>
            {!isYou && (
              <button
                type="button"
                className="slot-kick"
                disabled={disabled}
                onClick={() => onKick(slot.player_id)}
                aria-label={`Remove ${agent.name}`}
              >
                ×
              </button>
            )}
          </div>
        );
      })}
    </aside>
  );
}
