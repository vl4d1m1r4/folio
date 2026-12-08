-- Folio — commerce webhook events already handled (dedupe by event id).

CREATE TABLE IF NOT EXISTS commerce_events (
    id          TEXT PRIMARY KEY,
    type        TEXT NOT NULL,
    received_at TEXT NOT NULL
);

-- Emails already sent for an event whose delivery is still in progress, so a
-- retry after a partial failure doesn't send them again. Cleared once the
-- event is fully handled.
CREATE TABLE IF NOT EXISTS commerce_event_emails (
    event_id TEXT NOT NULL,
    kind     TEXT NOT NULL,
    PRIMARY KEY (event_id, kind)
);
