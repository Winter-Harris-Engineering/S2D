CREATE TABLE github_configuration (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    mode TEXT NOT NULL CHECK (mode IN ('public', 'enterprise')),
    enterprise_url TEXT NOT NULL,
    client_id TEXT NOT NULL,
    encrypted_secret BLOB NOT NULL,
    revision TEXT NOT NULL
);

CREATE TABLE github_identities (
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (issuer, subject)
);

CREATE TABLE github_flows (
    state_hash TEXT PRIMARY KEY,
    verifier TEXT NOT NULL,
    return_to TEXT NOT NULL,
    link_user_id TEXT NOT NULL,
    session_hash TEXT NOT NULL,
    revision TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX github_flows_expiry ON github_flows(expires_at);

CREATE TRIGGER github_flows_user_delete BEFORE DELETE ON users BEGIN
    DELETE FROM github_flows WHERE link_user_id = OLD.id OR session_hash IN (SELECT token_hash FROM sessions WHERE user_id = OLD.id);
END;
