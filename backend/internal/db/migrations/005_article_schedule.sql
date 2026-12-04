-- Folio — scheduled publishing and content-updated tracking.

-- Set when reader-visible content changes while the article is live; NULL otherwise.
ALTER TABLE articles ADD COLUMN content_updated_at DATETIME;

-- Small key/value store for background jobs (kept out of site_settings so it
-- never bumps the settings concurrency stamp).
CREATE TABLE IF NOT EXISTS scheduler_state (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
