import { displayName, getAgent, rankFor } from "../data/roster.js";
import { AgentPortrait } from "../components/AgentCard.jsx";
import { useEffect, useState } from "react";

function TeamColumn({ team, youId, delay, winner }) {
  const players = team?.players || [];
  const avg =
    team?.avg_rating ||
    (players.length
      ? Math.round(players.reduce((sum, p) => sum + (p.rating_at_match || 0), 0) / players.length)
      : 0);

  return (
    <div className={`team-col ${winner ? "is-winner" : ""}`} style={{ animationDelay: `${delay}ms` }}>
      <header>
        <h3>Team {team?.team || ""}{winner ? " · WIN" : ""}</h3>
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
                <span>
                  {player.rating_at_match} MMR
                  {player.accepted ? " · ready" : ""}
                </span>
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function useNow(intervalMs = 250) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs]);
  return now;
}

function formatRemain(ms) {
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${s}s`;
}

function headingFor(status) {
  switch (status) {
    case "SERVER_ALLOCATING":
    case "MATCHED":
      return { eyebrow: "Allocating", title: "FINDING SERVER" };
    case "READY":
      return { eyebrow: "Server ready", title: "READY UP" };
    case "IN_GAME":
      return { eyebrow: "Live", title: "IN GAME" };
    case "COMPLETED":
      return { eyebrow: "Match complete", title: "VICTORY SCREEN" };
    case "CANCELLED":
      return { eyebrow: "Match cancelled", title: "REQUEUED" };
    default:
      return { eyebrow: "Match found", title: "MATCH FOUND" };
  }
}

export function MatchFound({ me, match, returning, accepting, onReturn, onAccept, onCancel }) {
  const now = useNow();
  const teams = match?.teams || [];
  const team1 = teams.find((t) => t.team === 1) || teams[0];
  const team2 = teams.find((t) => t.team === 2) || teams[1];
  const rank = me ? rankFor(me.rating) : null;
  const status = match?.status || "MATCHED";
  const heading = headingFor(status);
  const deadline = match?.accept_deadline_at ? Date.parse(match.accept_deadline_at) : 0;
  const started = match?.started_at ? Date.parse(match.started_at) : 0;
  const youAccepted = (team1?.players || []).concat(team2?.players || []).some(
    (p) => p.player_id === me?.id && p.accepted,
  );
  const change = (match?.rating_changes || []).find((c) => c.player_id === me?.id);
  const server = match?.server;

  return (
    <div className="match-view">
      <div className="match-flare" />
      <header className="match-hero">
        <p className="eyebrow">{heading.eyebrow}</p>
        <h1>{heading.title}</h1>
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
        {server && (
          <p className="match-server">
            {server.id} · {server.host}:{server.port}
          </p>
        )}
        {(status === "MATCHED" || status === "SERVER_ALLOCATING") && (
          <p className="match-phase">Allocating a dedicated server…</p>
        )}
        {status === "READY" && deadline > 0 && (
          <p className="match-phase">Ready check · {formatRemain(deadline - now)} left</p>
        )}
        {status === "IN_GAME" && started > 0 && (
          <p className="match-phase">Match live · {Math.max(0, Math.floor((now - started) / 1000))}s</p>
        )}
        {status === "COMPLETED" && change && (
          <p className={`match-phase ${change.rating_after >= change.rating_before ? "is-up" : "is-down"}`}>
            MMR {change.rating_before} → {change.rating_after} ({change.rating_after - change.rating_before >= 0 ? "+" : ""}
            {change.rating_after - change.rating_before})
          </p>
        )}
        {status === "CANCELLED" && <p className="match-phase">Players were returned to the queue.</p>}
      </header>
      <div className="match-board">
        <TeamColumn team={team1} youId={me?.id} delay={120} winner={match?.winner_team === 1} />
        <div className="vs-mark">VS</div>
        <TeamColumn team={team2} youId={me?.id} delay={280} winner={match?.winner_team === 2} />
      </div>
      <div className="match-actions">
        {status === "READY" && !youAccepted && (
          <button type="button" className="primary-btn" disabled={accepting} onClick={onAccept}>
            {accepting ? "Ready…" : "Ready"}
          </button>
        )}
        {status === "READY" && (
          <button type="button" className="ghost-btn" disabled={returning} onClick={onCancel}>
            Cancel match
          </button>
        )}
        {(status === "COMPLETED" || status === "CANCELLED" || status === "IN_GAME" || status === "READY" || youAccepted) && (
          <button type="button" className="ghost-btn match-back" disabled={returning} onClick={onReturn}>
            {returning ? "Returning…" : "Return to lobby"}
          </button>
        )}
      </div>
    </div>
  );
}
