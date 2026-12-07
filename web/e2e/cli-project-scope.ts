import { expect } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { copyFileSync, existsSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

export function scopeCommands(cli: string, env: NodeJS.ProcessEnv) {
  function invoke(args: string[], status: number) {
    const result = spawnSync(cli, [...args, '--json'], { env, encoding: 'utf8' });
    expect(result.status, args.join(' ') + '\n' + result.stderr).toBe(status);
    expect(status === 0 ? result.stderr : result.stdout).toBe('');
    return JSON.parse(status === 0 ? result.stdout : result.stderr);
  }
  return { run: (...args: string[]) => invoke(args, 0), fail: (...args: string[]) => invoke(args, 1) };
}

export function verifyCLIActiveProject(cli: string, env: NodeJS.ProcessEnv, organization: string, server: string) {
  const { run, fail } = scopeCommands(cli, env);
  const empty = { server, organization: null, project: null };
  const noConfigPath = join(dirname(env.S2D_CONFIG!), 'unconfigured-scope.json');
  const unconfigured = scopeCommands(cli, { ...env, S2D_CONFIG: noConfigPath });
  expect(unconfigured.run('projects', 'current')).toEqual({ ...empty, server: '' });
  expect(unconfigured.run('projects', 'clear')).toEqual({ ...empty, server: '' });
  expect(existsSync(noConfigPath)).toBe(false);
  expect(run('projects', 'current')).toEqual(empty);
  expect(fail('issues', 'list').error).toContain('--project is required when no active project is set');
  const { project } = run('projects', 'create', '--organization', organization, '--name', 'Optional Scope');
  const other = run('projects', 'create', '--organization', organization, '--name', 'Explicit Scope').project;
  run('projects', 'list');
  expect(run('projects', 'current')).toEqual(empty);
  expect(run('issues', 'list', '--project', project.id)).toEqual([]);
  expect(run('projects', 'current')).toEqual(empty);
  const selected = run('projects', 'use', 'optional scope');
  expect(selected).toMatchObject({ server, organization: { id: project.organizationId, name: 'Engineering Workspace' }, project: { id: project.id, name: 'Optional Scope' } });
  expect(readFileSync(env.S2D_CONFIG!, 'utf8')).toContain('activeProject');
  const { label } = run('labels', 'create', '--name', 'Scoped', '--color', '#112233');
  const { milestone } = run('milestones', 'create', '--title', 'Scoped milestone');
  const { item } = run('issues', 'create', '--title', 'Uses active scope', '--labels', label.id, '--milestone', milestone.id);
  expect(item.projectId).toBe(project.id);
  expect(run('issues', 'list')).toHaveLength(1);
  expect(run('issues', 'show', '--number', String(item.number)).item.id).toBe(item.id);
  expect(run('issues', 'update', '--number', String(item.number), '--status', 'done').item.projectId).toBe(project.id);
  expect(run('issues', 'comment', '--number', String(item.number), '--body', 'Scoped comment').comment.workItemId).toBe(item.id);
  expect(run('labels', 'list')[0].id).toBe(label.id);
  expect(run('milestones', 'list')[0].id).toBe(milestone.id);
  expect(run('milestones', 'update', '--milestone', milestone.id, '--closed').milestone.closed).toBe(true);
  expect(fail('issues', 'delete', '--number', String(item.number)).error).toContain('--confirm');
  expect(fail('issues', 'create', '--title', 'Must not exist', '--project', '').error).toContain('must not be empty');
  expect(fail('projects', 'use', 'missing-scope-project').error).toContain('not available');
  expect(fail('projects', 'use', project.id, 'extra').error).toContain('invalid arguments');
  const override = run('issues', 'create', '--title', 'Explicit override', '--project', other.id).item;
  expect(override.projectId).toBe(other.id);
  expect(run('projects', 'current')).toEqual(selected);
  expect(run('issues', 'list')).toHaveLength(1);
  run('api', 'patch', '/projects/' + project.id, '--data', JSON.stringify({ name: 'Renamed Scope', description: '' }));
  expect(run('projects', 'current').project).toMatchObject({ id: project.id, name: 'Renamed Scope', slug: 'renamed-scope' });
  const human = spawnSync(cli, ['projects', 'current'], { env, encoding: 'utf8' });
  expect(human.status).toBe(0);
  for (const text of [server, 'Engineering Workspace', 'Renamed Scope', project.id]) expect(human.stdout).toContain(text);
  expect(run('issues', 'list')[0].id).toBe(item.id);
  // Slugs are unique per owner, including across organizations. Give the
  // original fixture project to an eligible member before creating its namesake.
  const member = run('api', 'get', '/admin/users?q=direct%40s2d.test').users[0];
  run('api', 'put', `/projects/${project.id}/owner/${member.id}`);
  const { organization: duplicateOrg } = run('api', 'post', '/admin/organizations', '--data', JSON.stringify({ name: 'CLI Scope Duplicate' }));
  const duplicate = run('projects', 'create', '--organization', duplicateOrg.id, '--name', 'Renamed Scope').project;
  for (const name of ['Renamed Scope', 'renamed-scope']) expect(fail('projects', 'use', name).error).toContain('ambiguous');
  expect(run('projects', 'use', project.id).project.id).toBe(project.id);
  expect(run('issues', 'delete', '--number', String(item.number), '--confirm').projectId).toBe(project.id);
  expect(run('labels', 'delete', '--label', label.id).projectId).toBe(project.id);
  expect(run('milestones', 'delete', '--milestone', milestone.id).projectId).toBe(project.id);

  // Separate config exercises real server selection and offline recovery without
  // changing the baseline administrator login or exposing its token.
  const copiedPath = join(dirname(env.S2D_CONFIG!), 'copied-scope.json');
  copyFileSync(env.S2D_CONFIG!, copiedPath);
  const copied = scopeCommands(cli, { ...env, S2D_CONFIG: copiedPath });
  copied.run('server', server);
  expect(copied.run('projects', 'current')).toEqual(empty);
  expect(JSON.parse(readFileSync(copiedPath, 'utf8')).activeProject).toBeUndefined();
  expect(JSON.parse(readFileSync(copiedPath, 'utf8')).token).toBeUndefined();
  const offline = { server: 'http://127.0.0.1:1', activeProject: { server, id: project.id } };
  writeFileSync(copiedPath, JSON.stringify(offline));
  expect(copied.run('projects', 'clear')).toEqual({ ...empty, server: offline.server });
  expect(copied.run('projects', 'clear')).toEqual({ ...empty, server: offline.server });

  run('api', 'delete', '/projects/' + project.id);
  expect(fail('projects', 'current').error).toContain('no longer available');
  expect(fail('issues', 'create', '--title', 'No fallback').error).toContain('no longer available');
  expect(run('issues', 'list', '--project', other.id)).toHaveLength(1);
  expect(run('issues', 'list', '--project', duplicate.id)).toHaveLength(0);
  expect(run('projects', 'clear')).toEqual(empty);
  for (const group of ['issues', 'labels', 'milestones']) expect(fail(group, 'list').error).toContain('s2d projects use');
  expect(run('projects', 'clear')).toEqual(empty);
  for (const id of [other.id, duplicate.id]) run('api', 'delete', '/projects/' + id);
  run('api', 'delete', '/admin/organizations/' + duplicateOrg.id);
}
