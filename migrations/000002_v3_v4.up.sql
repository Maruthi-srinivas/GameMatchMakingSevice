ALTER TABLE matches
    ADD COLUMN quality_score INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN rating_spread INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN team_delta INTEGER NOT NULL DEFAULT 0;

CREATE TABLE parties (
    id UUID PRIMARY KEY,
    leader_id UUID NOT NULL REFERENCES players (id),
    status TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE party_members (
    party_id UUID NOT NULL REFERENCES parties (id) ON DELETE CASCADE,
    player_id UUID NOT NULL REFERENCES players (id),
    PRIMARY KEY (party_id, player_id)
);

CREATE INDEX party_members_player_id_idx ON party_members (player_id);
CREATE INDEX parties_leader_id_idx ON parties (leader_id);
