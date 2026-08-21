import { useEffect, useState } from "react";

function formatElapsed(ms) {
  const total = Math.max(0, Math.floor(ms / 1000));
  const m = String(Math.floor(total / 60)).padStart(2, "0");
  const s = String(total % 60).padStart(2, "0");
  return `${m}:${s}`;
}

export function QueueOverlay({ startedAt, queueSize, onCancel }) {
  const [now, setNow] = useState(Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 250);
    return () => window.clearInterval(timer);
  }, []);

  return (
    <div className="queue-overlay">
      <div className="queue-scan" />
      <div className="queue-card">
        <p className="eyebrow">Matchmaking</p>
        <h2>Searching for match</h2>
        <div className="queue-orb">
          <span />
          <span />
          <span />
        </div>
        <dl className="queue-stats">
          <div>
            <dt>Elapsed</dt>
            <dd>{formatElapsed(now - startedAt)}</dd>
          </div>
          <div>
            <dt>Queue</dt>
            <dd>{queueSize || "—"}</dd>
          </div>
        </dl>
        <button type="button" className="ghost-btn" onClick={onCancel}>
          Cancel search
        </button>
      </div>
    </div>
  );
}
