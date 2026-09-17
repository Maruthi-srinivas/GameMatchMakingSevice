ALTER TABLE matches
    ADD COLUMN IF NOT EXISTS server_id TEXT,
    ADD COLUMN IF NOT EXISTS server_host TEXT,
    ADD COLUMN IF NOT EXISTS server_port INTEGER,
    ADD COLUMN IF NOT EXISTS connection_token TEXT,
    ADD COLUMN IF NOT EXISTS accept_deadline_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS completed_at TIMESTAMPTZ;

ALTER TABLE match_players
    ADD COLUMN IF NOT EXISTS accepted_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS game_servers (
    id TEXT PRIMARY KEY,
    host TEXT NOT NULL,
    port INTEGER NOT NULL,
    status TEXT NOT NULL,
    match_id UUID REFERENCES matches (id),
    region TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS game_servers_status_idx ON game_servers (status);
CREATE INDEX IF NOT EXISTS matches_status_idx ON matches (status);

CREATE TABLE IF NOT EXISTS match_results (
    match_id UUID PRIMARY KEY REFERENCES matches (id),
    winner_team SMALLINT NOT NULL,
    completed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS rating_history (
    id UUID PRIMARY KEY,
    player_id UUID NOT NULL REFERENCES players (id),
    match_id UUID NOT NULL REFERENCES matches (id),
    rating_before INTEGER NOT NULL,
    rating_after INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS rating_history_player_id_idx ON rating_history (player_id);
CREATE INDEX IF NOT EXISTS rating_history_match_id_idx ON rating_history (match_id);

INSERT INTO game_servers (id, host, port, status)
SELECT
    'gs-' || lpad(n::text, 2, '0'),
    'gs-' || lpad(n::text, 2, '0') || '.sim',
    7700 + n,
    'AVAILABLE'
FROM generate_series(1, 20) AS n
ON CONFLICT (id) DO NOTHING;
