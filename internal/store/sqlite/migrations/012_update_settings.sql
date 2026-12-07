CREATE TABLE update_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    repository TEXT NOT NULL,
    automatic_checks INTEGER NOT NULL DEFAULT 1 CHECK (automatic_checks IN (0, 1)),
    encrypted_token BLOB NOT NULL
);
