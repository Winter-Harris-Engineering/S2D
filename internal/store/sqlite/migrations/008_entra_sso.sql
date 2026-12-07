CREATE TABLE sso_configuration (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    tenant_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    encrypted_secret BLOB NOT NULL,
    revision TEXT NOT NULL
);

CREATE TABLE sso_identities (
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (issuer, subject)
);

CREATE TABLE sso_flows (
    state_hash TEXT PRIMARY KEY,
    nonce TEXT NOT NULL,
    verifier TEXT NOT NULL,
    return_to TEXT NOT NULL,
    link_user_id TEXT NOT NULL,
    session_hash TEXT NOT NULL,
    revision TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX sso_flows_expiry ON sso_flows(expires_at);
