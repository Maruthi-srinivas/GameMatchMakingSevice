CREATE TABLE players (
    id UUID PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    rating INTEGER NOT NULL,
    region TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE matches (
    id UUID PRIMARY KEY,
    game_mode TEXT NOT NULL,
    region TEXT NOT NULL,
    status TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE match_players (
    match_id UUID NOT NULL REFERENCES matches (id),
    player_id UUID NOT NULL REFERENCES players (id),
    team SMALLINT NOT NULL,
    rating_at_match INTEGER NOT NULL,
    PRIMARY KEY (match_id, player_id)
);

CREATE INDEX match_players_player_id_idx ON match_players (player_id);

INSERT INTO players (id, username, rating, region) VALUES
    ('00000000-0000-4000-8000-000000000001', 'player01', 800, 'na'),
    ('00000000-0000-4000-8000-000000000002', 'player02', 860, 'na'),
    ('00000000-0000-4000-8000-000000000003', 'player03', 920, 'na'),
    ('00000000-0000-4000-8000-000000000004', 'player04', 980, 'na'),
    ('00000000-0000-4000-8000-000000000005', 'player05', 1040, 'na'),
    ('00000000-0000-4000-8000-000000000006', 'player06', 1100, 'na'),
    ('00000000-0000-4000-8000-000000000007', 'player07', 1160, 'na'),
    ('00000000-0000-4000-8000-000000000008', 'player08', 1220, 'na'),
    ('00000000-0000-4000-8000-000000000009', 'player09', 1280, 'na'),
    ('00000000-0000-4000-8000-000000000010', 'player10', 1340, 'na'),
    ('00000000-0000-4000-8000-000000000011', 'player11', 1400, 'na'),
    ('00000000-0000-4000-8000-000000000012', 'player12', 1460, 'na'),
    ('00000000-0000-4000-8000-000000000013', 'player13', 1520, 'na'),
    ('00000000-0000-4000-8000-000000000014', 'player14', 1580, 'na'),
    ('00000000-0000-4000-8000-000000000015', 'player15', 1640, 'na'),
    ('00000000-0000-4000-8000-000000000016', 'player16', 1700, 'na'),
    ('00000000-0000-4000-8000-000000000017', 'player17', 1760, 'na'),
    ('00000000-0000-4000-8000-000000000018', 'player18', 1820, 'na'),
    ('00000000-0000-4000-8000-000000000019', 'player19', 1880, 'na'),
    ('00000000-0000-4000-8000-000000000020', 'player20', 1940, 'na');
