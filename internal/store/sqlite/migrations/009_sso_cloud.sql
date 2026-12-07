ALTER TABLE sso_configuration ADD COLUMN cloud TEXT NOT NULL DEFAULT 'public'
    CHECK (cloud IN ('public', 'usgovernment', 'china'));
