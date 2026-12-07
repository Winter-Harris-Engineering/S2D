-- Backfill projects created before organizations became mandatory. Each owner
-- receives an isolated organization so no existing projects are exposed to
-- unrelated users during migration.
INSERT OR IGNORE INTO organizations (id, name, slug, created_at)
SELECT
    'migrated-' || replace(p.owner_id, '-', ''),
    u.display_name || ' migrated projects',
    'migrated-' || replace(p.owner_id, '-', ''),
    MIN(p.created_at)
FROM projects p
JOIN users u ON u.id = p.owner_id
WHERE p.organization_id IS NULL OR trim(p.organization_id) = ''
GROUP BY p.owner_id, u.display_name;

INSERT OR IGNORE INTO organization_members (organization_id, user_id, created_at)
SELECT
    'migrated-' || replace(p.owner_id, '-', ''),
    p.owner_id,
    MIN(p.created_at)
FROM projects p
WHERE p.organization_id IS NULL OR trim(p.organization_id) = ''
GROUP BY p.owner_id;

UPDATE projects
SET organization_id = 'migrated-' || replace(owner_id, '-', '')
WHERE organization_id IS NULL OR trim(organization_id) = '';

-- Existing databases retain the original nullable column declaration. These
-- triggers give them the same invariant as newly created databases.
CREATE TRIGGER IF NOT EXISTS projects_require_organization_insert
BEFORE INSERT ON projects
WHEN NEW.organization_id IS NULL OR trim(NEW.organization_id) = ''
BEGIN
    SELECT RAISE(ABORT, 'project organization is required');
END;

CREATE TRIGGER IF NOT EXISTS projects_require_organization_update
BEFORE UPDATE OF organization_id ON projects
WHEN NEW.organization_id IS NULL OR trim(NEW.organization_id) = ''
BEGIN
    SELECT RAISE(ABORT, 'project organization is required');
END;

CREATE INDEX IF NOT EXISTS organization_members_user_id ON organization_members(user_id);
CREATE INDEX IF NOT EXISTS teams_organization_id ON teams(organization_id);
CREATE INDEX IF NOT EXISTS team_members_user_id ON team_members(user_id);
CREATE INDEX IF NOT EXISTS projects_organization_id ON projects(organization_id);
CREATE INDEX IF NOT EXISTS project_members_user_id ON project_members(user_id);
