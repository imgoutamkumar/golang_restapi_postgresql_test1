-- Down migration for 000001_initial
-- Intentionally keep pgcrypto installed on managed Postgres (Neon)
-- so other extensions/schemas are unaffected.
SELECT 1;