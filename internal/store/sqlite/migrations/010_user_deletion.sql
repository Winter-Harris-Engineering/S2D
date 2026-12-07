-- Preserve planning data while allowing a deleted account's attribution to be
-- cleared. Copy children before rebuilding their parent; foreign keys stay on.
CREATE TEMP TABLE saved_work_items AS SELECT * FROM work_items;
CREATE TEMP TABLE saved_work_item_activity AS SELECT * FROM work_item_activity;
CREATE TEMP TABLE saved_work_item_comments AS SELECT * FROM work_item_comments;
CREATE TEMP TABLE saved_work_item_labels AS SELECT * FROM work_item_labels;

DROP TABLE work_item_labels;
DROP TABLE work_item_comments;
DROP TABLE work_item_activity;
DROP TABLE work_items;

CREATE TABLE work_items (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    number INTEGER NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('backlog', 'ready', 'in_progress', 'done')),
    priority TEXT NOT NULL CHECK (priority IN ('low', 'medium', 'high', 'urgent')),
    assignee_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    creator_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    acceptance_notes TEXT NOT NULL DEFAULT '',
    due_at INTEGER,
    milestone_id TEXT REFERENCES project_milestones(id) ON DELETE SET NULL,
    UNIQUE (project_id, number)
);
INSERT INTO work_items SELECT * FROM saved_work_items;

CREATE TABLE work_item_activity (
    id TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    actor_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL CHECK (action IN ('created', 'updated')),
    detail TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
INSERT INTO work_item_activity SELECT * FROM saved_work_item_activity;

CREATE TABLE work_item_comments (
    id TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    author_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    body TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
INSERT INTO work_item_comments SELECT * FROM saved_work_item_comments;

CREATE TABLE work_item_labels (
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    label_id TEXT NOT NULL REFERENCES project_labels(id) ON DELETE CASCADE,
    PRIMARY KEY (work_item_id, label_id)
);
INSERT INTO work_item_labels SELECT * FROM saved_work_item_labels;

CREATE INDEX work_items_project_status ON work_items(project_id, status, number);
CREATE INDEX work_items_assignee_id ON work_items(assignee_id);
CREATE INDEX work_items_due_at ON work_items(project_id, due_at);
CREATE INDEX work_item_activity_item_created ON work_item_activity(work_item_id, created_at, id);
CREATE INDEX work_item_comments_item_created ON work_item_comments(work_item_id, created_at, id);
CREATE TRIGGER work_item_number_advance
AFTER INSERT ON work_items
BEGIN
    UPDATE projects
    SET next_issue_number = MAX(next_issue_number, NEW.number + 1)
    WHERE id = NEW.project_id;
END;

DROP TABLE saved_work_item_labels;
DROP TABLE saved_work_item_comments;
DROP TABLE saved_work_item_activity;
DROP TABLE saved_work_items;

-- Distinguish deleted people from originally unattributed system events.
ALTER TABLE audit_events ADD COLUMN actor_deleted INTEGER NOT NULL DEFAULT 0 CHECK (actor_deleted IN (0, 1));
