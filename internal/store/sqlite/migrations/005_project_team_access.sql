CREATE TABLE IF NOT EXISTS project_team_access (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    team_id TEXT NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('editor', 'viewer')),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (project_id, team_id)
);

CREATE INDEX IF NOT EXISTS project_team_access_team_id ON project_team_access(team_id);

CREATE TRIGGER IF NOT EXISTS project_team_access_same_organization_insert
BEFORE INSERT ON project_team_access
WHEN (SELECT organization_id FROM projects WHERE id = NEW.project_id) !=
     (SELECT organization_id FROM teams WHERE id = NEW.team_id)
BEGIN
    SELECT RAISE(ABORT, 'project and team must belong to the same organization');
END;

CREATE TRIGGER IF NOT EXISTS project_team_access_same_organization_update
BEFORE UPDATE OF project_id, team_id ON project_team_access
WHEN (SELECT organization_id FROM projects WHERE id = NEW.project_id) !=
     (SELECT organization_id FROM teams WHERE id = NEW.team_id)
BEGIN
    SELECT RAISE(ABORT, 'project and team must belong to the same organization');
END;

DROP VIEW IF EXISTS project_user_access;
CREATE VIEW project_user_access AS
SELECT
    project_id,
    user_id,
    CASE MAX(role_rank)
        WHEN 3 THEN 'owner'
        WHEN 2 THEN 'editor'
        ELSE 'viewer'
    END AS role,
    MIN(created_at) AS created_at
FROM (
    SELECT
        project_id,
        user_id,
        role,
        CASE role WHEN 'owner' THEN 3 WHEN 'editor' THEN 2 ELSE 1 END AS role_rank,
        created_at
    FROM project_members
    UNION ALL
    SELECT
        access.project_id,
        members.user_id,
        access.role,
        CASE access.role WHEN 'editor' THEN 2 ELSE 1 END AS role_rank,
        access.created_at
    FROM project_team_access access
    JOIN team_members members ON members.team_id = access.team_id
)
GROUP BY project_id, user_id;
