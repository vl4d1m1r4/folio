CREATE TABLE change_sets (id TEXT PRIMARY KEY, label TEXT NOT NULL, owner TEXT NOT NULL, user_id INTEGER,
  kind TEXT NOT NULL DEFAULT 'agent' CHECK (kind IN ('agent','undo')), undoes TEXT, undone_by TEXT,
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, last_write_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, closed_at DATETIME);
CREATE TABLE change_set_entities (change_set_id TEXT NOT NULL REFERENCES change_sets(id) ON DELETE CASCADE,
  entity_type TEXT NOT NULL, entity_key TEXT NOT NULL, before_json TEXT, before_exists INTEGER NOT NULL,
  after_hash TEXT NOT NULL DEFAULT '', seq INTEGER NOT NULL, PRIMARY KEY (change_set_id, entity_type, entity_key));
CREATE INDEX idx_change_sets_created ON change_sets(created_at);
