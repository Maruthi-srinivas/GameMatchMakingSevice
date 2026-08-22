import { hueFor, pingClass, rankFor } from "../data/roster.js";

export function AgentPortrait({ agent, size = "md" }) {
  const hue = hueFor(agent.name);
  return (
    <div
      className={`portrait portrait-${size}`}
      style={{
        "--h": hue,
        background: `linear-gradient(160deg, hsl(${hue} 70% 18%) 0%, hsl(${(hue + 40) % 360} 55% 8%) 55%, #07080d 100%)`,
      }}
    >
      <span className="portrait-sheen" />
      <span className="portrait-initials">{agent.name.slice(0, 2)}</span>
    </div>
  );
}

function lockMessage(status) {
  if (status === "MATCHED") return "This agent is in a match";
  if (status === "CLAIMED") return "This agent is matching";
  if (status === "QUEUED") return "This agent is in queue";
  return "";
}

export function AgentCard({ agent, status, selected, locked, onSelect }) {
  const rank = rankFor(agent.rating);
  const ping = pingClass(agent.latency_ms);
  const state = (status || "IDLE").toLowerCase();
  const tip = locked ? lockMessage(status) : "";

  return (
    <button
      type="button"
      className={`agent-card ${locked ? "is-locked" : ""} ${selected ? "is-selected" : ""}`}
      onClick={() => !locked && onSelect?.(agent)}
      aria-disabled={locked ? "true" : undefined}
      title={tip || undefined}
    >
      <AgentPortrait agent={agent} size="lg" />
      <div className="agent-card-body">
        <div className="agent-card-top">
          <span className={`rank-chip rank-${rank.id}`}>{rank.label}</span>
          <span className={`status-chip status-${state}`}>{status || "IDLE"}</span>
        </div>
        <h3>{agent.name}</h3>
        <p className="agent-role">{agent.role}</p>
        <div className="agent-meta">
          <span className="region-pill">{agent.region.toUpperCase()}</span>
          <span>{agent.rating} MMR</span>
          <span className={`ping ping-${ping}`}>{agent.latency_ms}ms</span>
        </div>
      </div>
      {tip && <span className="card-tooltip">{tip}</span>}
    </button>
  );
}
