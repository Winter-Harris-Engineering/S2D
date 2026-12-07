CREATE TABLE IF NOT EXISTS work_item_activity (
    id TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    actor_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    action TEXT NOT NULL CHECK (action IN ('created', 'updated')),
    detail TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS work_item_activity_item_created ON work_item_activity(work_item_id, created_at, id);

INSERT OR IGNORE INTO work_item_activity (id, work_item_id, actor_id, action, detail, created_at)
SELECT 'created-' || replace(id, '-', ''), id, creator_id, 'created', 'Created the issue', created_at
FROM work_items;
