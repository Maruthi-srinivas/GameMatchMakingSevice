UPDATE players SET rating = 800,  region = 'na' WHERE id = '00000000-0000-4000-8000-000000000001';
UPDATE players SET rating = 860,  region = 'na' WHERE id = '00000000-0000-4000-8000-000000000002';
UPDATE players SET rating = 920,  region = 'na' WHERE id = '00000000-0000-4000-8000-000000000003';
UPDATE players SET rating = 980,  region = 'na' WHERE id = '00000000-0000-4000-8000-000000000004';
UPDATE players SET rating = 1040, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000005';
UPDATE players SET rating = 1100, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000006';
UPDATE players SET rating = 1160, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000007';
UPDATE players SET rating = 1220, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000008';
UPDATE players SET rating = 1280, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000009';
UPDATE players SET rating = 1340, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000010';
UPDATE players SET rating = 1400, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000011';
UPDATE players SET rating = 1460, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000012';
UPDATE players SET rating = 1520, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000013';
UPDATE players SET rating = 1580, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000014';
UPDATE players SET rating = 1640, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000015';
UPDATE players SET rating = 1700, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000016';
UPDATE players SET rating = 1760, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000017';
UPDATE players SET rating = 1820, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000018';
UPDATE players SET rating = 1880, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000019';
UPDATE players SET rating = 1940, region = 'na' WHERE id = '00000000-0000-4000-8000-000000000020';

ALTER TABLE matches
    DROP COLUMN IF EXISTS avg_latency_ms,
    DROP COLUMN IF EXISTS latency_spread;

ALTER TABLE players
    DROP COLUMN IF EXISTS latency_ms;
