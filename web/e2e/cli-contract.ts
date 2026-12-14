import { expect } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { dirname, join } from 'node:path';

export function verifyOfflineCLIHelp(cli: string, env: NodeJS.ProcessEnv) {
  const offline = { ...env, S2D_CONFIG: join(dirname(env.S2D_CONFIG!), 'missing-help-config.json') };
  const commands = ['version', 'server', 'login', 'whoami', 'update', 'organizations', 'organizations list', 'projects', 'projects list', 'projects create', 'projects use', 'projects current', 'projects clear', 'issues', 'issues list', 'issues show', 'issues create', 'issues update', 'issues comment', 'issues delete', 'labels', 'labels list', 'labels create', 'labels delete', 'milestones', 'milestones list', 'milestones create', 'milestones update', 'milestones delete', 'api', 'api get', 'api post', 'api patch', 'api put', 'api delete'];
  for (const command of commands) {
    const result = spawnSync(cli, [...command.split(' '), '--help'], { env: offline, encoding: 'utf8' });
    expect(result.status, command + result.stderr).toBe(0);
    expect(result.stderr).toBe('');
    expect(result.stdout).toContain('Usage: s2d ' + command);
    expect(result.stdout).not.toContain('[fields]');
    expect(result.stdout).toMatch(/Options:|Commands:/);
    // Help names options with two dashes, as errors and examples do.
    expect(result.stdout, command).not.toMatch(/\n  -(?!-|h, --help\n)/);
  }
  const help = spawnSync(cli, ['help', 'issues', 'update'], { env: offline, encoding: 'utf8' });
  for (const option of ['acceptance-notes', 'acceptance-notes-file', 'assignee', 'description-file', 'due', 'if-version', 'labels', 'milestone', 'number', 'priority', 'project', 'status', 'title', 'json']) expect(help.stdout).toMatch(new RegExp(`\\n  --${option}( string| int)?\\n {8}\\S`));
  expect(help.stdout).toContain('Examples:');
  // Help says issue text is plain text and gives its limits in bytes.
  expect(help.stdout).toContain('Plain-text issue title, at most 200 bytes');
  expect(help.stdout).toContain('does not render Markdown');
  const failure = spawnSync(cli, ['issues', 'create', '--project', 'missing', '--title', 'Issue', '--json'], { env: offline, encoding: 'utf8' });
  expect(failure.status).toBe(1);
  expect(failure.stdout).toBe('');
  expect(JSON.parse(failure.stderr)).toMatchObject({ error: expect.stringContaining('no server configured') });
}

export function verifyCLIJSONWrites(cli: string, env: NodeJS.ProcessEnv, organization: string) {
  function run(...args: string[]) {
    const result = spawnSync(cli, [...args, '--json'], { env, encoding: 'utf8' });
    expect(result.status, args.join(' ') + '\n' + result.stderr).toBe(0);
    expect(result.stderr).toBe('');
    return JSON.parse(result.stdout);
  }
  function fail(...args: string[]) {
    const result = spawnSync(cli, [...args, '--json'], { env, encoding: 'utf8' });
    expect(result.status).toBe(1);
    expect(result.stdout).toBe('');
    return JSON.parse(result.stderr);
  }
  const { project } = run('projects', 'create', '--organization', organization, '--name', 'CLI JSON contract');
  expect(project).toMatchObject({ id: expect.any(String), organizationId: expect.any(String), slug: 'cli-json-contract', createdAt: expect.any(String) });
  const scope = ['--project', project.id];
  const { label } = run('labels', 'create', ...scope, '--name', 'Contract', '--color', '#3366cc');
  const { milestone } = run('milestones', 'create', ...scope, '--title', 'Contract release', '--description', 'Retain fields', '--due', '2026-12-01');
  expect(label).toMatchObject({ projectId: project.id, createdAt: expect.any(String) });
  expect(milestone).toMatchObject({ projectId: project.id, openCount: 0, doneCount: 0, createdAt: expect.any(String) });
  const { item } = run('issues', 'create', ...scope, '--title', '--help', '--description', 'Literal switch title', '--acceptance-notes', 'Keep JSON complete', '--labels', label.id, '--milestone', milestone.id);
  expect(item).toMatchObject({ number: 1, title: '--help', creatorId: expect.any(String), milestoneId: milestone.id, labels: [expect.objectContaining({ id: label.id })], acceptanceNotes: 'Keep JSON complete' });
  expect(run('issues', 'update', ...scope, '--number', '1', '--status', 'done').item).toMatchObject({ id: item.id, status: 'done', title: '--help', description: 'Literal switch title', labels: [expect.objectContaining({ id: label.id })] });
  const { comment } = run('issues', 'comment', ...scope, '--number', '1', '--body', '--json');
  expect(comment).toMatchObject({ id: expect.any(String), workItemId: item.id, body: '--json', author: expect.objectContaining({ id: expect.any(String) }), createdAt: expect.any(String) });
  expect(run('milestones', 'update', ...scope, '--milestone', milestone.id, '--closed').milestone).toMatchObject({ id: milestone.id, closed: true, description: 'Retain fields' });
  expect(run('milestones', 'update', ...scope, '--milestone', milestone.id, '--closed=false', '--due', 'none').milestone).toMatchObject({ closed: false, description: 'Retain fields' });
  expect(run('milestones', 'list', ...scope)).toContainEqual(expect.objectContaining({ id: milestone.id, doneCount: 1, openCount: 0 }));
  expect(fail('labels', 'create', ...scope, '--name', 'Invalid', '--color', 'red')).toMatchObject({ status: 400, error: expect.stringContaining('color') });
  expect(fail('projects', 'create', '--organization', organization, '--name', 'Must not exist', 'extra')).toHaveProperty('error');
  expect(fail('issues', 'create', ...scope, '--title', 'Must not exist', '--unknown')).toHaveProperty('error');
  const missingValue = spawnSync(cli, ['issues', 'create', ...scope, '--json', '--title'], { env, encoding: 'utf8' });
  expect(missingValue.status).toBe(1);
  expect(missingValue.stdout).toBe('');
  expect(JSON.parse(missingValue.stderr)).toMatchObject({ error: '--title needs a value; run s2d issues create --help' });
  expect(fail('issues', 'list', ...scope, '--labels', 'cli')).toEqual({ error: 'unknown flag --labels; run s2d issues list --help' });
  expect(fail('issues', 'show', ...scope, '--number', 'one')).toEqual({ error: '--number must be a whole number; run s2d issues show --help' });
  expect(fail('issues', 'delete', ...scope, '--number', '1')).toMatchObject({ error: expect.stringContaining('--confirm') });
  expect(run('issues', 'list', ...scope)).toHaveLength(1);
  expect(run('issues', 'delete', ...scope, '--number', '1', '--confirm')).toEqual({ deleted: true, resource: 'issue', projectId: project.id, id: item.id, number: 1 });
  expect(fail('issues', 'show', ...scope, '--number', '1')).toMatchObject({ status: 404 });
  expect(run('labels', 'delete', ...scope, '--label', label.id)).toEqual({ deleted: true, resource: 'label', projectId: project.id, id: label.id });
  expect(run('milestones', 'delete', ...scope, '--milestone', milestone.id)).toEqual({ deleted: true, resource: 'milestone', projectId: project.id, id: milestone.id });
  expect(run('api', 'delete', '/projects/' + project.id)).toBeNull();
}
