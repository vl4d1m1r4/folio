-- A variant is sellable once published_at (RFC3339 UTC) is set and has passed,
-- evaluated at read time so scheduled products go on sale without a resync.
ALTER TABLE catalog_variants ADD COLUMN published_at TEXT;
ALTER TABLE catalog_variants DROP COLUMN published;
