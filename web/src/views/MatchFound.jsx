import { displayName, getAgent, rankFor } from "../data/roster.js";
import { AgentPortrait } from "../components/AgentCard.jsx";

function TeamColumn({ team, youId, delay }) {
  const players = team?.players || [];
  const avg =
    team?.avg_rating ||
    (players.length
      ? Math.round(players.reduce((sum, p) => sum + (p.rating_at_match || 0), 0) / players.length)
      : 0);

  return (
    <div className="team-col" style={{ animationDelay: `${delay}ms` }}>
      <header>
        <h3>Team {team?.team || ""}</h3>
        <span>{avg} avg MMR</span>
      </header>
      <ul>
        {players.map((player, index) => {
          const agent = getAgent(player.player_id);
          const name = agent?.name || displayName(player.player_id, player.username);
          const isYou = player.player_id === youId;
          return (
            <li
              key={player.player_id}
              className={isYou ? "is-you" : ""}
              style={{ animationDelay: `${delay + 80 + index * 70}ms` }}
            >
              {agent ? <AgentPortrait agent={agent} size="xs" /> : <div className="portrait portrait-xs" />}
              <div>
                <strong>
                  {name}
                  {isYou ? " · YOU" : ""}
                </strong>
                <span>{player.rating_at_match} MMR</span>
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

export function MatchFound({ me, match, returning, onReturn }) {
  const teams = match?.teams || [];
  const team1 = teams.find((t) => t.team === 1) || teams[0];
  const team2 = teams.find((t) => t.team === 2) || teams[1];
  const rank = me ? rankFor(me.rating) : null;

  return (
    <div className="match-view">
      <div className="match-flare" />
      <header className="match-hero">
        <p className="eyebrow">Match found</p>
        <h1>MATCH FOUND</h1>
        <p className="match-meta">
          {match?.game_mode?.replaceAll("_", " ")} · {match?.region?.toUpperCase()}
          {rank ? ` · ${rank.label}` : ""}
        </p>
        <dl className="match-stats">
          <div>
            <dt>Quality</dt>
            <dd>{match?.quality_score ?? "—"}</dd>
          </div>
          <div>
            <dt>Avg ping</dt>
            <dd>{match?.avg_latency_ms ?? "—"}ms</dd>
          </div>
          <div>
            <dt>Ping spread</dt>
            <dd>{match?.latency_spread ?? "—"}ms</dd>
          </div>
        </dl>
      </header>
      <div className="match-board">
        <TeamColumn team={team1} youId={me?.id} delay={120} />
        <div className="vs-mark">VS</div>
        <TeamColumn team={team2} youId={me?.id} delay={280} />
      </div>
      <button type="button" className="ghost-btn match-back" disabled={returning} onClick={onReturn}>
        {returning ? "Returning…" : "Return to lobby"}
      </button>
    </div>
  );
}
