ALTER TABLE players
    ADD COLUMN IF NOT EXISTS latency_ms INTEGER NOT NULL DEFAULT 50;

ALTER TABLE matches
    ADD COLUMN IF NOT EXISTS avg_latency_ms INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS latency_spread INTEGER NOT NULL DEFAULT 0;

UPDATE players SET rating = 800,  region = 'na', latency_ms = 25  WHERE id = '00000000-0000-4000-8000-000000000001';
UPDATE players SET rating = 860,  region = 'na', latency_ms = 27  WHERE id = '00000000-0000-4000-8000-000000000002';
UPDATE players SET rating = 920,  region = 'na', latency_ms = 29  WHERE id = '00000000-0000-4000-8000-000000000003';
UPDATE players SET rating = 980,  region = 'na', latency_ms = 31  WHERE id = '00000000-0000-4000-8000-000000000004';
UPDATE players SET rating = 1040, region = 'na', latency_ms = 33  WHERE id = '00000000-0000-4000-8000-000000000005';
UPDATE players SET rating = 1100, region = 'na', latency_ms = 35  WHERE id = '00000000-0000-4000-8000-000000000006';
UPDATE players SET rating = 1160, region = 'na', latency_ms = 37  WHERE id = '00000000-0000-4000-8000-000000000007';
UPDATE players SET rating = 1220, region = 'na', latency_ms = 39  WHERE id = '00000000-0000-4000-8000-000000000008';
UPDATE players SET rating = 1280, region = 'na', latency_ms = 41  WHERE id = '00000000-0000-4000-8000-000000000009';
UPDATE players SET rating = 1340, region = 'na', latency_ms = 43  WHERE id = '00000000-0000-4000-8000-000000000010';
UPDATE players SET rating = 800,  region = 'na', latency_ms = 150 WHERE id = '00000000-0000-4000-8000-000000000011';
UPDATE players SET rating = 860,  region = 'na', latency_ms = 157 WHERE id = '00000000-0000-4000-8000-000000000012';
UPDATE players SET rating = 920,  region = 'na', latency_ms = 164 WHERE id = '00000000-0000-4000-8000-000000000013';
UPDATE players SET rating = 980,  region = 'na', latency_ms = 171 WHERE id = '00000000-0000-4000-8000-000000000014';
UPDATE players SET rating = 1040, region = 'na', latency_ms = 178 WHERE id = '00000000-0000-4000-8000-000000000015';
UPDATE players SET rating = 800,  region = 'eu', latency_ms = 30  WHERE id = '00000000-0000-4000-8000-000000000016';
UPDATE players SET rating = 860,  region = 'eu', latency_ms = 35  WHERE id = '00000000-0000-4000-8000-000000000017';
UPDATE players SET rating = 920,  region = 'eu', latency_ms = 40  WHERE id = '00000000-0000-4000-8000-000000000018';
UPDATE players SET rating = 980,  region = 'eu', latency_ms = 45  WHERE id = '00000000-0000-4000-8000-000000000019';
UPDATE players SET rating = 1040, region = 'eu', latency_ms = 50  WHERE id = '00000000-0000-4000-8000-000000000020';
