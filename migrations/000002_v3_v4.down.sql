DROP TABLE IF EXISTS party_members;
DROP TABLE IF EXISTS parties;

ALTER TABLE matches
    DROP COLUMN IF EXISTS quality_score,
    DROP COLUMN IF EXISTS rating_spread,
    DROP COLUMN IF EXISTS team_delta;
