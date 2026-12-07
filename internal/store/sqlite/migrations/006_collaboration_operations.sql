CREATE TABLE project_labels (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    color TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE (project_id, name COLLATE NOCASE)
);

CREATE TABLE project_milestones (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    due_at INTEGER,
    closed INTEGER NOT NULL DEFAULT 0 CHECK (closed IN (0, 1)),
    created_at INTEGER NOT NULL,
    UNIQUE (project_id, title COLLATE NOCASE)
);

ALTER TABLE work_items ADD COLUMN acceptance_notes TEXT NOT NULL DEFAULT '';
ALTER TABLE work_items ADD COLUMN due_at INTEGER;
ALTER TABLE work_items ADD COLUMN milestone_id TEXT REFERENCES project_milestones(id) ON DELETE SET NULL;

CREATE TABLE work_item_labels (
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    label_id TEXT NOT NULL REFERENCES project_labels(id) ON DELETE CASCADE,
    PRIMARY KEY (work_item_id, label_id)
);

CREATE TABLE work_item_comments (
    id TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    author_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    body TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX work_item_comments_item_created ON work_item_comments(work_item_id, created_at, id);
CREATE INDEX work_items_due_at ON work_items(project_id, due_at);

CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    actor_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT NOT NULL,
    target_name TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

CREATE INDEX audit_events_created ON audit_events(created_at DESC, id DESC);
CREATE INDEX audit_events_target ON audit_events(target_type, target_id, created_at DESC);
