-- Each issue counts the changes to its fields and labels, so a client can
-- update it only if nobody changed it after the client read it.
ALTER TABLE work_items ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1);

-- Deleting a label or milestone removes it from issues, which changes them.
CREATE TRIGGER project_label_deleted_issue_versions
BEFORE DELETE ON project_labels
BEGIN
    UPDATE work_items SET version = version + 1
    WHERE id IN (SELECT work_item_id FROM work_item_labels WHERE label_id = OLD.id);
END;

CREATE TRIGGER project_milestone_deleted_issue_versions
BEFORE DELETE ON project_milestones
BEGIN
    UPDATE work_items SET version = version + 1 WHERE milestone_id = OLD.id;
END;
