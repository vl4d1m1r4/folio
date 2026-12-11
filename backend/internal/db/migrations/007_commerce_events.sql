-- Folio — commerce webhook events (dedupe by event id).

-- Events fully handled: every email sent (or skipped as unconfigured).
CREATE TABLE IF NOT EXISTS commerce_events (
    id          TEXT PRIMARY KEY,
    type        TEXT NOT NULL,
    received_at TEXT NOT NULL
);

-- Emails already sent for an event not yet fully handled, so a retry after a
-- failure or a crash doesn't send them again. Cleared when the event is
-- recorded in commerce_events.
CREATE TABLE IF NOT EXISTS commerce_event_emails (
    event_id TEXT NOT NULL,
    kind     TEXT NOT NULL,
    PRIMARY KEY (event_id, kind)
);
