INSERT INTO players (id, username, rating, region, latency_ms)
SELECT
    ('00000000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid,
    'load' || lpad(n::text, 4, '0'),
    800 + ((n % 20) * 30),
    CASE WHEN n <= 2000 THEN 'na' ELSE 'eu' END,
    25 + ((n % 15) * 4)
FROM generate_series(1001, 2200) AS n
ON CONFLICT (id) DO NOTHING;
