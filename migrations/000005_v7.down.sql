DROP TABLE IF EXISTS rating_history;
DROP TABLE IF EXISTS match_results;
DROP TABLE IF EXISTS game_servers;

ALTER TABLE match_players
    DROP COLUMN IF EXISTS accepted_at;

ALTER TABLE matches
    DROP COLUMN IF EXISTS server_id,
    DROP COLUMN IF EXISTS server_host,
    DROP COLUMN IF EXISTS server_port,
    DROP COLUMN IF EXISTS connection_token,
    DROP COLUMN IF EXISTS accept_deadline_at,
    DROP COLUMN IF EXISTS started_at,
    DROP COLUMN IF EXISTS completed_at;
