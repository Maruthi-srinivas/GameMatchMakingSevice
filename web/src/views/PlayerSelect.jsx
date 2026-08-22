import { ROSTER } from "../data/roster.js";
import { AgentCard } from "../components/AgentCard.jsx";

export function PlayerSelect({ statuses, onSelect }) {
  const na = ROSTER.filter((p) => p.region === "na");
  const eu = ROSTER.filter((p) => p.region === "eu");

  const renderGrid = (players) =>
    players.map((agent, index) => {
      const status = statuses[agent.id]?.status || "IDLE";
      const locked = status === "MATCHED" || status === "CLAIMED" || status === "QUEUED";
      return (
        <div key={agent.id} className="select-card" style={{ animationDelay: `${index * 40}ms` }}>
          <AgentCard agent={agent} status={status} locked={locked} onSelect={onSelect} />
        </div>
      );
    });

  return (
    <div className="select-view">
      <header className="select-hero">
        <p className="eyebrow">BEMATCH // RANKED</p>
        <h1>Select your agent</h1>
        <p className="lede">
          Choose a seed operative. Locked cards are already queued, matching, or in a live match — restart Redis to reset the pool.
        </p>
      </header>
      <section>
        <h2 className="region-head">North America</h2>
        <div className="agent-grid">{renderGrid(na)}</div>
      </section>
      <section>
        <h2 className="region-head">Europe</h2>
        <div className="agent-grid">{renderGrid(eu)}</div>
      </section>
    </div>
  );
}
