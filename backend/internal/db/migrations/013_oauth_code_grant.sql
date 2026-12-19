-- The grant an authorization code was exchanged for, so that presenting the
-- code again revokes that grant and its tokens (OAuth 2.1 §4.1.2).
ALTER TABLE oauth_codes ADD COLUMN grant_id INTEGER REFERENCES agent_grants(id) ON DELETE SET NULL;
