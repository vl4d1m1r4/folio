CREATE TABLE oauth_clients (client_id TEXT PRIMARY KEY, client_name TEXT NOT NULL, redirect_uris TEXT NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, first_authorized_at DATETIME);
CREATE TABLE agent_grants (id INTEGER PRIMARY KEY AUTOINCREMENT,
  client_id TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE, scopes TEXT NOT NULL, resource TEXT NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, last_used_at DATETIME, revoked_at DATETIME);
CREATE TABLE agent_tokens (id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL CHECK (kind IN ('pat','oauth_access','oauth_refresh')), name TEXT NOT NULL DEFAULT '',
  token_hash TEXT NOT NULL UNIQUE, scopes TEXT NOT NULL,
  user_id INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
  grant_id INTEGER REFERENCES agent_grants(id) ON DELETE CASCADE,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, expires_at DATETIME, last_used_at DATETIME,
  revoked_at DATETIME, rotated_at DATETIME);
CREATE TABLE oauth_codes (code_hash TEXT PRIMARY KEY,
  client_id TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE, redirect_uri TEXT NOT NULL,
  code_challenge TEXT NOT NULL, scopes TEXT NOT NULL, resource TEXT NOT NULL, expires_at DATETIME NOT NULL, used_at DATETIME);
