ALTER TABLE projects ADD COLUMN next_issue_number INTEGER NOT NULL DEFAULT 1 CHECK (next_issue_number >= 1);

UPDATE projects
SET next_issue_number = COALESCE(
    (SELECT MAX(number) + 1 FROM work_items WHERE project_id = projects.id),
    1
);

CREATE TRIGGER work_item_number_advance
AFTER INSERT ON work_items
BEGIN
    UPDATE projects
    SET next_issue_number = MAX(next_issue_number, NEW.number + 1)
    WHERE id = NEW.project_id;
END;
