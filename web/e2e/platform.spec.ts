import { expect, test, type Locator, type Page } from '@playwright/test';
import { execFileSync, spawn, spawnSync, type ChildProcessWithoutNullStreams } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import process from 'node:process';
import { verifyCLIJSONWrites, verifyOfflineCLIHelp } from './cli-contract';
import { verifyCLIIssueTextFiltersAndVersions } from './cli-issues';
import { scopeCommands, verifyCLIActiveProject } from './cli-project-scope';

const cli = process.env.S2D_E2E_CLI;
const serverVersion = (JSON.parse(readFileSync('package.json', 'utf8')) as { version: string }).version;
// The CLI is versioned and released separately from the server.
const cliVersion = process.env.S2D_E2E_CLI_VERSION ?? sourceCLIVersion();

function sourceCLIVersion() {
  const match = /^var Version = "([^"]+)"\r?$/m.exec(readFileSync('../internal/cli/version.go', 'utf8'));
  if (!match) throw new Error('internal/cli/version.go must declare the CLI version');
  return match[1];
}
const cliConfig = process.env.S2D_E2E_CLI_CONFIG;
const baseURL = process.env.S2D_E2E_BASE_URL ?? 'http://127.0.0.2:8080';
const serverHost = process.env.S2D_E2E_SERVER_HOST ?? '127.0.0.2';
const adminName = process.env.S2D_E2E_ADMIN_USER ?? 'E2E Administrator';
const adminEmail = process.env.S2D_E2E_ADMIN_EMAIL ?? 'admin@s2d.test';
const adminPassword = process.env.S2D_E2E_ADMIN_PASS ?? 'correct horse battery staple';
const setupToken = process.env.S2D_E2E_SETUP_TOKEN ?? '';
const rotatedAdminPassword = `${adminPassword} rotated`;

function cliEnvironment() {
  if (!cliConfig) throw new Error('S2D_E2E_CLI_CONFIG is required');
  return { ...process.env, S2D_CONFIG: cliConfig };
}

function runCLI(...args: string[]) {
  if (!cli) throw new Error('S2D_E2E_CLI is required');
  return execFileSync(cli, args, { encoding: 'utf8', env: cliEnvironment() });
}

function runCLIFailure(...args: string[]) {
  if (!cli) throw new Error('S2D_E2E_CLI is required');
  const result = spawnSync(cli, args, { encoding: 'utf8', env: cliEnvironment() });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

function startCLILogin(env: NodeJS.ProcessEnv = cliEnvironment()): { process: ChildProcessWithoutNullStreams; userCode: Promise<string>; output: () => string; stdout: () => string; stderr: () => string } {
  if (!cli) throw new Error('S2D_E2E_CLI is required');
  const child = spawn(cli, ['login', '--no-browser', '--json'], { env });
  let combined = '', stdout = '', stderr = '';
  let settled = false;
  const userCode = new Promise<string>((resolve, reject) => {
    const timeout = setTimeout(() => reject(new Error(`Timed out waiting for device code. Output:\n${combined}`)), 15_000);
    const inspect = (chunk: Buffer) => {
      combined += chunk.toString();
      const match = combined.match(/"userCode":"([A-Z0-9]{4}-[A-Z0-9]{4})"/);
      if (match && !settled) {
        settled = true;
        clearTimeout(timeout);
        resolve(match[1]);
      }
    };
    child.stdout.on('data', (chunk: Buffer) => { stdout += chunk.toString(); inspect(chunk); });
    child.stderr.on('data', (chunk: Buffer) => { stderr += chunk.toString(); inspect(chunk); });
    child.once('error', reject);
    child.once('exit', (code) => {
      if (!settled) reject(new Error(`s2d login exited with ${code}. Output:\n${combined}`));
    });
  });
  return { process: child, userCode, output: () => combined, stdout: () => stdout, stderr: () => stderr };
}

function waitForSuccess(child: ChildProcessWithoutNullStreams, output: () => string) {
  if (child.exitCode !== null) {
    return child.exitCode === 0
      ? Promise.resolve()
      : Promise.reject(new Error(`s2d login exited with ${child.exitCode}. Output:\n${output()}`));
  }
  return new Promise<void>((resolve, reject) => {
    const timeout = setTimeout(() => {
      child.kill('SIGTERM');
      reject(new Error(`Timed out waiting for s2d login. Output:\n${output()}`));
    }, 30_000);
    child.once('exit', (code) => {
      clearTimeout(timeout);
      if (code === 0) resolve();
      else reject(new Error(`s2d login exited with ${code}. Output:\n${output()}`));
    });
    child.once('error', (error) => {
      clearTimeout(timeout);
      reject(error);
    });
  });
}

const memberPassword = 'correct horse battery staple';

async function createUser(page: Page, displayName: string, email: string) {
  await page.getByRole('tab', { name: 'Users' }).click();
  await page.getByRole('button', { name: 'Create user' }).click();
  const dialog = page.getByRole('dialog', { name: 'Create user' });
  await dialog.getByLabel('Display name').fill(displayName);
  await dialog.getByLabel('Email').fill(email);
  await dialog.getByLabel('Initial password').fill(memberPassword);
  await dialog.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText(email, { exact: true })).toBeVisible();
}

// clickCardOn clicks a project card where text is drawn. Clicking the card
// rather than the text keeps Playwright's check that the card, through its Open
// board link's ::after, receives the click, so the click waits for a closing
// dialog to go instead of landing in it.
async function clickCardOn(card: Locator, text: Locator, options: Parameters<Locator['click']>[0] = {}) {
  const cardBox = await card.boundingBox();
  const textBox = await text.boundingBox();
  if (!cardBox || !textBox) throw new Error('The project card or its text is not visible');
  await card.click({ ...options, position: { x: textBox.x - cardBox.x + textBox.width / 2, y: textBox.y - cardBox.y + textBox.height / 2 } });
}

async function login(page: Page, email: string) {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Sign in to your workspace' })).toBeVisible();
  await expect(page.getByText('Manage projects, collaborators, and the work that matters.', { exact: true })).toHaveCount(0);
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Password').fill(memberPassword);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: /Good to see you/ })).toBeVisible();
  await expect(page.getByText('A focused view of your team’s software projects.', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Projects you can currently access', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Purpose-built for small teams.', { exact: true })).toHaveCount(0);
}

test('organization workspaces and native CLI workflows', async ({ page, browser }, testInfo) => {
  if (!setupToken) throw new Error('Run scripts/e2e.sh, which supplies the logged setup token as S2D_E2E_SETUP_TOKEN');
  const setupResponse = page.waitForResponse((response) => response.url().endsWith('/api/v1/setup'));
  const browserDiagnostic = page.waitForEvent('console', {
    predicate: (message) => message.type() === 'debug' && message.text().startsWith('[S2D web] API response'),
  });
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Create the breakglass administrator' })).toBeVisible();
  const setupRequestID = await (await setupResponse).headerValue('x-request-id');
  expect(setupRequestID).toMatch(/^[A-Z2-7]{26,64}$/);
  expect(await (await browserDiagnostic).args()[1].jsonValue()).toMatchObject({ method: 'GET', status: 200, request_id: setupRequestID });
  await page.getByLabel('Setup token').fill(setupToken);
  await page.getByLabel('Display name').fill(adminName);
  await page.getByLabel('Email').fill(adminEmail);
  await page.getByLabel('Password', { exact: true }).fill(adminPassword);
  await page.getByLabel('Confirm password').fill(adminPassword);
  await page.getByRole('button', { name: 'Initialize s2d' }).click();
  await expect(page.getByRole('heading', { name: /Good to see you/ })).toBeVisible();

  await page.getByRole('link', { name: 'Projects' }).click();
  await expect(page.getByText('Create organization-owned workspaces and control who can access them.', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Organization required')).toBeVisible();
  await expect(page.getByRole('button', { name: 'New project' })).toBeDisabled();

  await page.getByRole('link', { name: 'Administration' }).click();
  await expect(page.getByRole('heading', { name: 'Administration' })).toBeVisible();
  await expect(page.getByText('Manage identities and the structure of your workspace.', { exact: true })).toHaveCount(0);
  await createUser(page, 'Direct Member', 'direct@s2d.test');
  await createUser(page, 'Team Member', 'team@s2d.test');
  await createUser(page, 'Organization Outsider', 'outsider@s2d.test');
  const userPaging = await page.evaluate(async () => {
    const first = await (await fetch("/api/v1/admin/users?limit=1")).json() as { users: Array<{ email: string }>; page: { total: number; nextCursor?: string } };
    if (!first.page.nextCursor) throw new Error("Expected a next user cursor");
    const second = await (await fetch(`/api/v1/admin/users?limit=1&cursor=${encodeURIComponent(first.page.nextCursor)}`)).json() as { users: Array<{ email: string }> };
    const searched = await (await fetch("/api/v1/admin/users?q=direct%40s2d.test&limit=100")).json() as { users: Array<{ email: string }> };
    return { first: first.users.length, second: second.users.length, total: first.page.total, searched: searched.users.map((user) => user.email) };
  });
  expect(userPaging).toEqual({ first: 1, second: 1, total: 4, searched: ["direct@s2d.test"] });

  await page.getByRole('link', { name: 'Organizations' }).click();
  await expect(page.getByRole('heading', { name: 'Organizations', exact: true })).toBeVisible();
  await expect(page.getByText('Choose an organization to open its members, teams, and projects.', { exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'New organization' }).click();
  let dialog = page.getByRole('dialog', { name: 'Create organization' });
  await dialog.getByLabel('Name').fill('Disposable Organization');
  await dialog.getByRole('button', { name: 'Create organization' }).click();
  await expect(dialog).toBeHidden();
  await page.getByRole('heading', { name: 'Disposable Organization', exact: true }).click();
  page.once('dialog', (confirmation) => confirmation.accept());
  await page.getByRole('button', { name: 'Delete organization' }).click();
  await expect(page).toHaveURL(/\/organizations$/);
  await expect(page.getByRole('heading', { name: 'Disposable Organization', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'New organization' }).click();
  dialog = page.getByRole('dialog', { name: 'Create organization' });
  await dialog.getByLabel('Name').fill('Engineering');
  await expect(dialog.getByLabel('Slug')).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Create organization' }).click();
  await expect(dialog).toBeHidden();
  await page.getByRole('heading', { name: 'Engineering', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Engineering', exact: true })).toBeVisible();
  await expect(page.getByText('0', { exact: true })).toHaveCount(3);

  await page.getByRole('button', { name: 'Edit organization' }).click();
  dialog = page.getByRole('dialog', { name: 'Edit organization' });
  await dialog.getByLabel('Name').fill('Engineering Workspace');
  await dialog.getByRole('button', { name: 'Save organization' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Engineering Workspace', exact: true })).toBeVisible();

  await expect(page.getByText('Direct and team-derived membership', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Teams within this organization', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Project workspaces and access', { exact: true })).toHaveCount(0);
  await page.getByRole('link', { name: /^\d+ Members$/ }).click();
  await expect(page.getByRole('heading', { name: 'Membership' })).toBeVisible();
  await expect(page.getByText('Effective membership includes direct access and membership inherited from teams.', { exact: true })).toHaveCount(0);
  await page.getByRole('textbox', { name: 'Add direct organization member' }).click();
  await page.getByRole('option', { name: 'Direct Member · direct@s2d.test' }).click();
  await page.getByRole('button', { name: 'Add member' }).click();
  await expect(page.getByText('direct@s2d.test', { exact: true })).toBeVisible();
  await expect(page.getByText('Direct member', { exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'New team' }).click();
  dialog = page.getByRole('dialog', { name: 'Create team' });
  await dialog.getByLabel('Name').fill('Platform');
  await expect(dialog.getByLabel('Slug')).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Create team' }).click();
  await expect(dialog).toBeHidden();
  await page.getByRole('button', { name: 'Manage Platform members' }).click();
  dialog = page.getByRole('dialog', { name: 'Team members · Platform' });
  await dialog.getByLabel('Add team member').click();
  await page.getByRole('option', { name: 'Team Member · team@s2d.test' }).click();
  await dialog.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(dialog.getByText('team@s2d.test', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Team · Platform')).toBeVisible();

  await page.getByRole('link', { name: 'Teams' }).click();
  await expect(page.getByRole('heading', { name: 'Teams', exact: true })).toBeVisible();
  await expect(page.getByText('Manage organization teams and use them as reusable project access groups.', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Platform', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'New team' }).click();
  dialog = page.getByRole('dialog', { name: 'Create team' });
  await dialog.getByLabel('Organization').click();
  await page.getByRole('option', { name: 'Engineering Workspace' }).click();
  await dialog.getByLabel('Name').fill('Quality');
  await dialog.getByRole('button', { name: 'Create team' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Quality', exact: true })).toBeVisible();
  page.once('dialog', (confirmation) => confirmation.accept());  await page.getByLabel('Delete Quality').click();  await expect(page.getByRole('heading', { name: 'Quality', exact: true })).toHaveCount(0);

  if (!cli) throw new Error('S2D_E2E_CLI is required');
  verifyOfflineCLIHelp(cli, cliEnvironment());
  expect(runCLI('issues', '--help')).toContain('Usage: s2d issues');
  expect(runCLI('issues', 'show', '--help')).toContain('Usage: s2d issues show');
  expect(runCLI('issues', 'comment', '--help')).toContain('--body-file');
  expect(runCLI('api', 'get', '--help')).toContain('Usage: s2d api get');
  expect(runCLI('version')).toBe(`s2d v${cliVersion}\n`);
  expect(JSON.parse(runCLI('version', '--json'))).toEqual({ version: cliVersion });
  const health = await page.evaluate(async () => (await fetch('/api/v1/health')).json() as Promise<{ version: string }>);
  expect(health.version).toBe(serverVersion);
  expect(runCLI('server', serverHost)).toContain(`Connected to s2d at ${baseURL}`);
  expect(JSON.parse(runCLI('server', serverHost, '--json'))).toEqual({ server: baseURL, authenticated: false });
  const cliLogin = startCLILogin();
  const userCode = await cliLogin.userCode;
  await page.goto(`/device?code=${encodeURIComponent(userCode)}`);
  await expect(page.getByRole('heading', { name: 'Authorize the CLI' })).toBeVisible();
  await page.getByRole('button', { name: 'Authorize device' }).click();
  await expect(page.getByRole('heading', { name: 'Device authorized' })).toBeVisible();
  await waitForSuccess(cliLogin.process, cliLogin.output);
  expect(JSON.parse(cliLogin.stdout())).toEqual({ server: baseURL, authenticated: true });
  expect(JSON.parse(cliLogin.stderr())).toMatchObject({ event: 'authorization_required', userCode });
  expect(cliLogin.output()).not.toMatch(/accessToken|deviceCode/);
  verifyCLIJSONWrites(cli, cliEnvironment(), 'engineering-workspace');
  verifyCLIActiveProject(cli, cliEnvironment(), 'engineering-workspace', baseURL);
  verifyCLIIssueTextFiltersAndVersions(cli!, cliEnvironment(), 'engineering-workspace', adminEmail.toLowerCase());

  expect(runCLI('whoami')).toContain(`${adminName} <${adminEmail.toLowerCase()}> (admin)`);
  expect(JSON.parse(runCLI('whoami', '--json'))).toMatchObject({ email: adminEmail.toLowerCase(), role: 'admin' });
  const diagnosticCLI = spawnSync(cli!, ['whoami', '--json'], { encoding: 'utf8', env: { ...cliEnvironment(), S2D_CLI_DEBUG: '1' } });
  expect(diagnosticCLI.status).toBe(0);
  expect(JSON.parse(diagnosticCLI.stdout)).toMatchObject({ email: adminEmail.toLowerCase(), role: 'admin' });
  expect(diagnosticCLI.stderr.trim().split('\n').map((line) => JSON.parse(line))).toEqual([
    expect.objectContaining({ component: 'cli', msg: 'response received', status: 200, request_id: expect.stringMatching(/^[A-Z2-7]{26,64}$/) }),
    expect.objectContaining({ component: 'cli', msg: 'command finished', command: 'whoami', ok: true }),
  ]);
  const cliIdentity = JSON.parse(runCLI('api', 'get', '/me')) as { user: { email: string } };
  expect(cliIdentity.user.email).toBe(adminEmail.toLowerCase());
  const badAPIPath = runCLIFailure('api', 'get', 'https://elsewhere.example/me');
  expect(badAPIPath.status).not.toBe(0);
  expect(JSON.parse(badAPIPath.output)).toMatchObject({ error: expect.stringContaining('path must be relative') });
  expect(runCLI('organizations', 'list')).toContain('engineering-workspace\tEngineering Workspace');
  expect(JSON.parse(runCLI('organizations', 'list', '--json'))).toContainEqual(expect.objectContaining({ slug: 'engineering-workspace' }));
  const missingOrganization = runCLIFailure('projects', 'create', '--name', 'Missing Organization');
  expect(missingOrganization.status).not.toBe(0);
  expect(missingOrganization.output).toContain('--organization');
  expect(runCLI('projects', 'create', '--organization', 'engineering-workspace', '--name', 'CLI Project', '--description', 'Created by the s2d CLI')).toContain('Created CLI Project');
  const cliProjectID = await page.evaluate(async () => {
    const response = await fetch("/api/v1/projects?limit=100&q=CLI%20Project");
    const result = await response.json() as { projects: Array<{ id: string; slug: string }> };
    const project = result.projects.find((candidate) => candidate.slug === "cli-project");
    if (!project) throw new Error("CLI Project was not returned by the API");
    return project.id;
  });
  expect(runCLI('labels', 'list', '--project', 'cli-project')).toContain('No labels in CLI Project');
  expect(runCLI('milestones', 'list', '--project', 'cli-project')).toContain('No milestones in CLI Project');
  expect(JSON.parse(runCLI('labels', 'list', '--project', 'cli-project', '--json'))).toEqual([]);
  expect(JSON.parse(runCLI('milestones', 'list', '--project', 'cli-project', '--json'))).toEqual([]);
  expect(runCLI('labels', 'create', '--project', 'cli-project', '--name', 'Feature', '--color', '#3366cc')).toContain('Created label Feature');
  expect(runCLI('milestones', 'create', '--project', 'cli-project', '--title', 'Release One', '--description', 'First usable release', '--due', '2026-10-01')).toContain('Created milestone Release One');
  expect(runCLI('labels', 'list', '--project', 'cli-project')).toContain('Feature\t#3366cc');
  expect(runCLI('milestones', 'list', '--project', 'cli-project')).toContain('Release One\topen\t2026-10-01');
  expect(JSON.parse(runCLI('labels', 'list', '--project', 'cli-project', '--json'))).toContainEqual(expect.objectContaining({ name: 'Feature', color: '#3366cc' }));
  expect(JSON.parse(runCLI('milestones', 'list', '--project', 'cli-project', '--json'))).toContainEqual(expect.objectContaining({ title: 'Release One', openCount: 0, doneCount: 0 }));
  const invalidLabel = runCLIFailure('labels', 'create', '--project', 'cli-project', '--name', 'Invalid', '--color', 'red');
  expect(invalidLabel.status).not.toBe(0);
  expect(invalidLabel.output).toContain('color must be a six-digit hex color');
  const cliProjects = runCLI('projects', 'list');
  expect(cliProjects).toContain('cli-project');
  expect(cliProjects).toContain('CLI Project');
  expect(JSON.parse(runCLI('projects', 'list', '--json'))).toContainEqual(expect.objectContaining({ id: cliProjectID, slug: 'cli-project' }));
  // Links start with the server's public URL, which scripts/e2e.sh sets to the base URL.
  const issueLink = `${baseURL}/projects/${cliProjectID}/issues/1`;
  expect(runCLI('issues', 'create', '--project', 'cli-project', '--title', 'Bootstrap project tracking from CLI', '--description', 'Created and completed entirely through the s2d CLI.', '--acceptance-notes', 'CLI and browser verification pass', '--due', '2026-10-01', '--milestone', 'Release One', '--labels', 'Feature', '--priority', 'high')).toBe(`Created #1 Bootstrap project tracking from CLI\n${issueLink}\n`);
  expect(runCLI('issues', 'list', '--project', 'cli-project')).toContain('#1\tbacklog\thigh\tunassigned\tBootstrap project tracking from CLI');
  expect(JSON.parse(runCLI('issues', 'list', '--project', 'cli-project', '--status', 'backlog', '--json'))).toContainEqual(expect.objectContaining({ number: 1, title: 'Bootstrap project tracking from CLI' }));
  expect(runCLI('issues', 'update', '--project', 'cli-project', '--number', '1', '--status', 'done', '--assignee', adminEmail)).toBe(`Updated #1 Bootstrap project tracking from CLI (done, high)\n${issueLink}\n`);
  expect(runCLI('issues', 'comment', '--project', 'cli-project', '--number', '1', '--body', 'Verified through the real CLI')).toMatch(new RegExp(`^Commented on #1 Bootstrap project tracking from CLI\\n${issueLink.replace(/[.]/g, '\\.')}#comment-[0-9a-f-]{36}\\n$`));  expect(runCLI('issues', 'list', '--project', 'cli-project', '--query', 'Bootstrap', '--status', 'done')).toContain('#1	done');
  const cliCommentFile = join(dirname(cliConfig!), 'multiline-comment.md');
  writeFileSync(cliCommentFile, 'First line\nSecond line\n', { encoding: 'utf8', mode: 0o600 });
  const conflictingComment = runCLIFailure('issues', 'comment', '--project', 'cli-project', '--number', '1', '--body', 'inline', '--body-file', cliCommentFile);
  expect(conflictingComment.status).not.toBe(0);
  expect(conflictingComment.output).toContain('exactly one');
  expect(runCLI('issues', 'comment', '--project', 'cli-project', '--number', '1', '--body-file', cliCommentFile)).toContain('Commented on #1');
  const linkedComment = (JSON.parse(runCLI('issues', 'comment', '--project', 'cli-project', '--number', '1', '--body', 'Open the issue at this comment', '--json')) as { comment: { id: string; url: string } }).comment;
  expect(linkedComment.url).toBe(`${issueLink}#comment-${linkedComment.id}`);
  expect(runCLI('issues', 'list', '--project', 'cli-project')).toContain(`#1\tdone\thigh\t${adminName} <${adminEmail.toLowerCase()}>\tBootstrap project tracking from CLI`);
  const cliIssue = runCLI('issues', 'show', '--project', 'cli-project', '--number', '1');
  expect(cliIssue).toContain('#1 Bootstrap project tracking from CLI');
  expect(cliIssue).toContain('Status: done');
  expect(cliIssue).toContain('\nAcceptance notes:\n  CLI and browser verification pass\n');  expect(cliIssue).toContain('Milestone: Release One');  expect(cliIssue).toContain('Labels: Feature');  expect(cliIssue).toContain('Verified through the real CLI');
  expect(cliIssue).toContain(`Assignee: ${adminName} <${adminEmail.toLowerCase()}>`);
  expect(cliIssue).toContain(`Creator: ${adminName} <${adminEmail.toLowerCase()}>`);
  expect(cliIssue).toContain('Due: 2026-10-01\n');
  expect(cliIssue).toContain('\nDescription:\n  Created and completed entirely through the s2d CLI.\n');
  expect(cliIssue).toMatch(/\nCreated: \d{4}-\d\d-\d\d \d\d:\d\d [+-]\d\d:\d\d\nUpdated: /);
  expect(cliIssue).toContain('\nActivity:\n');
  expect(cliIssue).toContain(`\nLink: ${issueLink}\n`);
  expect(JSON.parse(runCLI('issues', 'list', '--project', 'cli-project', '--json', '--fields', 'number,url'))).toContainEqual({ number: 1, url: issueLink });
  expect(cliIssue).toContain('\tCommented:\n  First line\n  Second line\n');
  expect(cliIssue.indexOf('Created the issue')).toBeLessThan(cliIssue.indexOf('Changed status from backlog to done'));
  expect(cliIssue.indexOf('Changed status from backlog to done')).toBeLessThan(cliIssue.indexOf('Verified through the real CLI'));
  expect(JSON.parse(runCLI('issues', 'show', '--project', 'cli-project', '--number', '1', '--json'))).toMatchObject({ item: { number: 1, status: 'done' }, comments: expect.arrayContaining([expect.objectContaining({ body: 'First line\nSecond line' })]) });
  expect(cliIssue).toContain(`${adminName} <${adminEmail.toLowerCase()}>\tCreated the issue`);
  expect(cliIssue).toContain('Changed status from backlog to done');
  expect(runCLI('labels', 'create', '--project', 'cli-project', '--name', 'Disposable', '--color', '#7950f2')).toContain('Created label Disposable');
  expect(runCLI('labels', 'delete', '--project', 'cli-project', '--label', 'Disposable')).toContain('Deleted label Disposable');
  expect(runCLI('milestones', 'create', '--project', 'cli-project', '--title', 'Temporary target')).toContain('Created milestone Temporary target');
  expect(runCLI('milestones', 'update', '--project', 'cli-project', '--milestone', 'Temporary target', '--title', 'Updated target', '--closed', '--due', '2026-12-01')).toContain('Updated milestone Updated target (closed)');
  expect(runCLI('milestones', 'list', '--project', 'cli-project')).toContain('Updated target\tclosed\t2026-12-01');
  expect(runCLI('milestones', 'update', '--project', 'cli-project', '--milestone', 'Updated target', '--closed=false', '--due', 'none')).toContain('Updated milestone Updated target (open)');
  expect(runCLI('milestones', 'delete', '--project', 'cli-project', '--milestone', 'Updated target')).toContain('Deleted milestone Updated target');
  expect(runCLI('milestones', 'list', '--project', 'cli-project')).not.toContain('Updated target');
  expect(runCLI('labels', 'list', '--project', 'cli-project')).not.toContain('Disposable');

  await page.getByRole('link', { name: 'Organizations' }).click();
  await page.getByRole('heading', { name: 'Engineering Workspace', exact: true }).click();
  await page.getByRole('link', { name: /^\d+ (Accessible projects|Projects)$/ }).click();
  await expect(page.getByRole('heading', { name: 'Engineering Workspace', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'CLI Project' })).toBeVisible();
  await page.getByRole('button', { name: 'New project' }).click();
  dialog = page.getByRole('dialog', { name: 'Create project' });
  await dialog.getByLabel('Name').fill('Web Project');
  await expect(dialog.getByLabel('Slug')).toHaveCount(0);
  await dialog.getByLabel('Description').fill('Created through the s2d web application');
  await dialog.getByRole('button', { name: 'Create project' }).click();
  await expect(page.getByRole('heading', { name: 'Web Project' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'CLI Project' })).toBeVisible();

  await page.getByRole('button', { name: 'Edit Web Project' }).click();
  dialog = page.getByRole('dialog', { name: 'Edit project' });
  await dialog.getByLabel('Name').fill('Web Project Updated');
  await dialog.getByRole('button', { name: 'Save project' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Web Project Updated' })).toBeVisible();

  await page.getByRole('button', { name: 'Manage CLI Project access' }).click();
  dialog = page.getByRole('dialog', { name: 'Access · CLI Project' });
  await dialog.getByLabel('Add user').click();
  await expect(page.getByRole('option', { name: 'Direct Member · direct@s2d.test' })).toBeVisible();
  await expect(page.getByRole('option', { name: 'Team Member · team@s2d.test' })).toBeVisible();
  await expect(page.getByRole('option', { name: /Organization Outsider/ })).toHaveCount(0);
  await page.getByRole('option', { name: 'Direct Member · direct@s2d.test' }).click();
  await dialog.getByRole('button', { name: 'Add project member' }).click();
  await expect(dialog.getByText('direct@s2d.test', { exact: true })).toBeVisible();
  await dialog.getByLabel('Add team').click();
  await page.getByRole('option', { name: 'Platform', exact: true }).click();
  await dialog.getByLabel('Team role').click();
  await page.getByRole('option', { name: 'Editor', exact: true }).click();
  await dialog.getByRole('button', { name: 'Add project team' }).click();
  await expect(dialog.getByRole('button', { name: 'Remove Platform team access' })).toBeVisible();
  await expect(dialog.getByText('Everyone currently in this team', { exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  const accessTrigger = page.getByRole('button', { name: 'Manage CLI Project access' });
  await accessTrigger.focus();
  await page.keyboard.press('Enter');
  dialog = page.getByRole('dialog', { name: 'Access · CLI Project' });
  await expect(dialog.getByRole('heading', { name: 'Teams' })).toBeVisible();
  await expect(dialog.getByRole('heading', { name: 'People' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(accessTrigger).toBeFocused();

  // A click anywhere on a project card opens its board; the card's buttons
  // keep opening their dialogs. The card has one link, named for the project.
  const organizationProjectsURL = page.url();
  let cliCard = page.locator('.project-card').filter({ has: page.getByRole('heading', { name: 'CLI Project', exact: true }) });
  await expect(cliCard.getByRole('link')).toHaveCount(1);
  await expect(cliCard.getByRole('link', { name: 'Open board for CLI Project' })).toBeVisible();
  await cliCard.getByRole('button', { name: 'Edit CLI Project' }).click();
  dialog = page.getByRole('dialog', { name: 'Edit project' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  expect(page.url()).toBe(organizationProjectsURL);
  // Keyboard order is unchanged, and the whole card shows focus while Open board has it.
  await cliCard.getByRole('button', { name: 'Edit CLI Project' }).focus();
  await page.keyboard.press('Shift+Tab');
  await expect(cliCard.getByRole('link', { name: 'Open board for CLI Project' })).toBeFocused();
  await expect(cliCard).toHaveCSS('outline-style', 'solid');
  const boardInNewTab = page.context().waitForEvent('page', { timeout: 10_000 });
  // The card's text lies under the link's ::after, so a click on it lands on the link.
  await clickCardOn(cliCard, cliCard.getByRole('heading', { name: 'CLI Project', exact: true }), { modifiers: ['ControlOrMeta'] });
  const newTab = await boardInNewTab;
  await expect(newTab).toHaveURL(`${baseURL}/projects/${cliProjectID}`);
  await newTab.close();
  const boardFromMiddleClick = page.context().waitForEvent('page', { timeout: 10_000 });
  await cliCard.click({ button: 'middle', position: { x: 16, y: 16 } });
  await (await boardFromMiddleClick).close();
  expect(page.url()).toBe(organizationProjectsURL);
  await cliCard.click({ position: { x: 16, y: 16 } });
  await expect(page).toHaveURL(`${baseURL}/projects/${cliProjectID}`);
  await expect(page.getByRole('heading', { name: 'CLI Project', exact: true })).toBeVisible();

  await page.goto('/projects');
  cliCard = page.locator('.project-card').filter({ has: page.getByRole('heading', { name: 'CLI Project', exact: true }) });
  await cliCard.getByRole('button', { name: 'Manage CLI Project' }).click();
  dialog = page.getByRole('dialog', { name: 'Access · CLI Project' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(`${baseURL}/projects`);
  await clickCardOn(cliCard, cliCard.getByText('Engineering Workspace', { exact: true }));
  await expect(page).toHaveURL(`${baseURL}/projects/${cliProjectID}`);

  const organizations = await page.evaluate(async () => (await fetch('/api/v1/organizations')).json() as Promise<{ organizations: Array<{ id: string; slug: string }> }>);
  const engineeringID = organizations.organizations.find((organization) => organization.slug === 'engineering-workspace')?.id;
  if (!engineeringID) throw new Error('Engineering organization was not returned by the API');

  const machineProject = JSON.parse(runCLI('api', 'post', '/projects', '--data', JSON.stringify({ organizationId: engineeringID, name: 'Automation Project', description: 'Created by a structured CLI request' }))) as { project: { id: string } };
  const machineProjectID = machineProject.project.id;
  expect(JSON.parse(runCLI('api', 'get', `/projects/${machineProjectID}`))).toMatchObject({ project: { name: 'Automation Project' } });
  expect(JSON.parse(runCLI('api', 'patch', `/projects/${machineProjectID}`, '--data', JSON.stringify({ name: 'Automation Project Updated', description: 'Updated by a structured CLI request' })))).toMatchObject({ project: { slug: 'automation-project-updated' } });
  const directUser = JSON.parse(runCLI('api', 'get', '/admin/users?q=direct%40s2d.test')) as { users: Array<{ id: string }> };
  const directUserID = directUser.users[0]?.id;
  if (!directUserID) throw new Error('Direct Member was not returned to the structured CLI');
  expect(JSON.parse(runCLI('api', 'put', `/projects/${machineProjectID}/members/${directUserID}`, '--data', JSON.stringify({ role: 'viewer' })))).toBeNull();
  expect((JSON.parse(runCLI('api', 'get', `/projects/${machineProjectID}/direct-members`)) as { members: Array<{ user: { id: string } }> }).members).toContainEqual(expect.objectContaining({ user: expect.objectContaining({ id: directUserID }) }));
  expect(JSON.parse(runCLI('api', 'delete', `/projects/${machineProjectID}/members/${directUserID}`))).toBeNull();
  expect(JSON.parse(runCLI('api', 'delete', `/projects/${machineProjectID}`))).toBeNull();
  const removedMachineProject = runCLIFailure('api', 'get', `/projects/${machineProjectID}`);
  expect(removedMachineProject.status).not.toBe(0);
  expect(JSON.parse(removedMachineProject.output)).toMatchObject({ status: 404, error: expect.any(String) });

  await page.goto(`/projects/${cliProjectID}`);
  await expect(page.getByRole('heading', { name: 'CLI Project', exact: true })).toBeVisible();
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Skip to main content' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('main')).toBeFocused();
  await page.getByRole('button', { name: 'Settings' }).click();
  dialog = page.getByRole('dialog', { name: 'Project settings' });
  await dialog.getByLabel('Description').fill('Created by the s2d CLI and managed from the project workspace.');
  await dialog.getByRole('button', { name: 'Save settings' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Created by the s2d CLI and managed from the project workspace.')).toBeVisible();
  await page.getByRole('button', { name: 'Planning fields' }).click();  dialog = page.getByRole('dialog', { name: 'Planning fields' });  await dialog.getByLabel('Label name').fill('Browser');  await dialog.getByRole('button', { name: 'Add label' }).click();  await expect(dialog.getByText('Browser', { exact: true })).toBeVisible();  await dialog.getByLabel('Milestone title').fill('Browser Milestone');  await dialog.getByLabel('Description').fill('Browser-created delivery target');  await dialog.getByLabel('Due date').fill('2026-11-01');  await dialog.getByRole('button', { name: 'Add milestone' }).click();  await expect(dialog.getByText('Browser Milestone', { exact: true })).toBeVisible();  await page.keyboard.press('Escape');  await expect(dialog).toBeHidden();
  const fieldsTrigger = page.getByRole('button', { name: 'Planning fields' });
  await fieldsTrigger.focus();
  await page.keyboard.press('Enter');
  dialog = page.getByRole('dialog', { name: 'Planning fields' });
  await expect(dialog.getByRole('heading', { name: 'Labels' })).toBeVisible();
  await expect(dialog.getByRole('heading', { name: 'Milestones' })).toBeVisible();
  await expect(page.getByText('Progress across all project issues', { exact: true })).toHaveCount(0);
  await expect(dialog.getByText('Create a shared vocabulary for categorizing project work.', { exact: true })).toHaveCount(0);
  await expect(dialog.getByText('Group work around a target and optional due date.', { exact: true })).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath('planning-fields.png') });
  await dialog.getByRole('button', { name: 'Close dialog', exact: true }).focus();
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await expect(fieldsTrigger).toBeFocused();
  await page.getByRole('button', { name: 'New issue' }).first().click();
  dialog = page.getByRole('dialog', { name: 'New issue' });
  const futureIssueDate = new Date(Date.now() + 30 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
  await expect(dialog.getByText('A project-local issue number is assigned automatically.', { exact: true })).toHaveCount(0);
  await dialog.getByLabel('Title').fill('Implement project planner');
  await dialog.getByLabel('Description').fill('Deliver an accessible board and compact list with permission-aware editing.');
  await dialog.getByLabel('Acceptance notes').fill('The planner workflow passes in Chromium.');  await dialog.getByLabel('Due date').fill(futureIssueDate);  await dialog.getByLabel('Milestone').click();  await page.getByRole('option', { name: 'Browser Milestone', exact: true }).click();  await dialog.getByLabel('Labels').click();  await page.getByRole('option', { name: 'Browser', exact: true }).click();
  await dialog.getByLabel('Priority').click();
  await page.getByRole('option', { name: 'High', exact: true }).click();
  await dialog.getByLabel('Assignee').click();
  await page.getByRole('option', { name: /Team Member · editor/ }).click();
  await dialog.getByRole('button', { name: 'Create issue' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('region', { name: 'Backlog' }).getByText('Implement project planner')).toBeVisible();

  await page.getByText('Implement project planner', { exact: true }).click();
  dialog = page.getByRole('dialog', { name: 'Issue #2' });
  await expect(page).toHaveURL(new RegExp(`/projects/${cliProjectID}/issues/2$`));
  await expect(dialog.getByRole('heading', { name: 'Activity' })).toBeVisible();
  await expect(dialog.getByRole('heading', { name: 'Discussion' })).toBeVisible();
  await expect(dialog.getByText('Every project member can contribute; authors and administrators can remove comments.', { exact: true })).toHaveCount(0);
  await expect(dialog.getByText('A durable history of field changes.', { exact: true })).toHaveCount(0);
  await expect(dialog.getByText(/created the issue/i)).toBeVisible();
  await expect(dialog.getByLabel('Acceptance notes')).toHaveValue('The planner workflow passes in Chromium.');  await expect(dialog.getByLabel('Due date')).toHaveValue(futureIssueDate);  await expect(dialog.getByText('Browser', { exact: true }).first()).toBeVisible();  await dialog.getByLabel('Add comment').fill('Browser discussion verified');  await dialog.getByRole('button', { name: 'Comment', exact: true }).click();  await expect(dialog.getByText('Browser discussion verified', { exact: true })).toBeVisible();
  await dialog.getByLabel('Status').click();
  await page.getByRole('option', { name: 'In progress', exact: true }).click();
  await dialog.getByLabel('Priority').click();
  await page.getByRole('option', { name: 'Urgent', exact: true }).click();
  await dialog.getByRole('button', { name: 'Save issue' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('region', { name: 'In progress' }).getByText('Implement project planner')).toBeVisible();
  await page.goto(`/projects/${cliProjectID}/issues/2`);
  dialog = page.getByRole('dialog', { name: 'Issue #2' });
  await expect(dialog.getByText(/changed status from backlog to in_progress/i)).toBeVisible();
  await expect(dialog.getByText(/changed priority from high to urgent/i)).toBeVisible();
  await dialog.getByRole('heading', { name: 'Discussion' }).scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('issue-discussion-desktop.png') });
  await page.setViewportSize({ width: 390, height: 844 });
  await dialog.getByRole('heading', { name: 'Activity' }).scrollIntoViewIfNeeded();
  await expect(dialog.getByRole('heading', { name: 'Discussion' })).toBeVisible();
  await expect(dialog.getByText('Browser discussion verified', { exact: true })).toBeVisible();
  await expect(dialog.getByRole('heading', { name: 'Activity' })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('issue-discussion-mobile.png') });
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto(`/projects/${cliProjectID}`);
  const keyboardSearch = page.getByRole('textbox', { name: 'Search issues' });
  await keyboardSearch.focus();
  await page.keyboard.type('Implement project planner');
  const resultStatus = page.getByRole('status').filter({ hasText: 'Showing 1–1 of 1 issues' });
  await expect(resultStatus).toBeVisible();
  await expect(resultStatus).toHaveAttribute('aria-live', 'polite');
  await expect(resultStatus).toHaveAttribute('aria-atomic', 'true');
  const resultRegion = await resultStatus.elementHandle();
  await page.keyboard.press('ControlOrMeta+A');
  await page.keyboard.type('No matching accessibility fixture');
  await expect(page.getByRole('status')).toHaveText('Showing 0 issues');
  expect(await resultRegion!.evaluate((node) => node.isConnected)).toBe(true);
  await page.keyboard.press('ControlOrMeta+A');
  await page.keyboard.press('Backspace');
  await expect(page.getByRole('region', { name: 'In progress' }).getByRole('heading', { name: /^In progress\s*, 1 issue$/ })).toBeVisible();

  const keyboardCard = page.getByRole('region', { name: 'In progress' }).getByRole('button', { name: /Implement project planner/ });
  await keyboardCard.focus();
  await page.keyboard.press('Enter');
  let keyboardDialog = page.getByRole('dialog', { name: 'Issue #2' });
  await expect(keyboardDialog.getByLabel('Title')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(keyboardDialog).toBeHidden();
  await expect(keyboardCard).toBeFocused();

  await page.keyboard.press('Enter');
  keyboardDialog = page.getByRole('dialog', { name: 'Issue #2' });
  const keyboardDescription = keyboardDialog.getByLabel('Description');
  await keyboardDescription.focus();
  await page.keyboard.press('ControlOrMeta+A');
  await page.keyboard.type('Keyboard editing verified in Chromium.');
  await keyboardDialog.getByLabel('Add comment').focus();
  await page.keyboard.type('Keyboard discussion verified');
  await page.keyboard.press('Tab');
  await expect(keyboardDialog.getByRole('button', { name: 'Comment', exact: true })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(keyboardDialog.getByText('Keyboard discussion verified')).toBeVisible();
  await keyboardDialog.getByRole('button', { name: 'Save issue' }).focus();
  await page.keyboard.press('Enter');
  await expect(keyboardDialog).toBeHidden();
  await page.getByText('List', { exact: true }).click();
  const plannerRow = page.getByRole('row').filter({ hasText: 'Implement project planner' });
  await expect(plannerRow.getByRole('button', { name: '#2 · Implement project planner' })).toBeVisible();
  await expect(plannerRow.getByText('Urgent', { exact: true })).toBeVisible();
  await page.getByRole('textbox', { name: 'Filter by status' }).click();
  await page.getByRole('option', { name: 'Done', exact: true }).click();
  await expect(page.getByRole('button', { name: '#1 · Bootstrap project tracking from CLI' })).toBeVisible();
  await expect(page.getByText('Implement project planner', { exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Clear' }).click();
  await page.getByLabel('Search issues').fill('no matching issue');
  await expect(page.getByRole('heading', { name: 'No issues match these filters' })).toBeVisible();
  await page.getByRole('button', { name: 'Clear' }).click();

  const directContext = await browser.newContext({ baseURL });
  const directPage = await directContext.newPage();
  await login(directPage, 'direct@s2d.test');
  const memberScopeEnv = { ...cliEnvironment(), S2D_CONFIG: join(dirname(cliConfig!), 'member-scope.json') };
  const memberScope = scopeCommands(cli, memberScopeEnv);
  memberScope.run('server', baseURL);
  const memberCLI = startCLILogin(memberScopeEnv);
  const memberCode = await memberCLI.userCode;
  await directPage.goto(`/device?code=${encodeURIComponent(memberCode)}`);
  await directPage.getByRole('button', { name: 'Authorize device' }).click();
  await waitForSuccess(memberCLI.process, memberCLI.output);
  expect(memberScope.run('projects', 'current').project).toBeNull();
  const scopeAdmin = scopeCommands(cli, cliEnvironment());
  const accessProject = scopeAdmin.run('projects', 'create', '--organization', engineeringID, '--name', 'Revoked CLI Scope').project;
  scopeAdmin.run('api', 'put', `/projects/${accessProject.id}/members/${directUserID}`, '--data', JSON.stringify({ role: 'viewer' }));
  expect(memberScope.run('projects', 'use', accessProject.id).project.currentRole).toBe('viewer');
  expect(memberScope.run('issues', 'list')).toEqual([]);
  expect(memberScope.fail('issues', 'create', '--title', 'Viewer cannot write').status).toBe(403);
  scopeAdmin.run('api', 'delete', `/projects/${accessProject.id}/members/${directUserID}`);
  expect(memberScope.fail('projects', 'current').error).toContain('no longer available');
  expect(memberScope.fail('issues', 'create', '--title', 'Revoked cannot write').error).toContain('no longer available');
  expect(memberScope.run('issues', 'list', '--project', cliProjectID).length).toBeGreaterThan(0);
  expect(scopeAdmin.run('issues', 'list', '--project', accessProject.id)).toEqual([]);
  expect(memberScope.run('projects', 'clear').project).toBeNull();
  scopeAdmin.run('api', 'delete', `/projects/${accessProject.id}`);
  await directPage.goto('/');
  await directPage.getByRole('link', { name: 'Organizations' }).click();
  await directPage.getByRole('heading', { name: 'Engineering Workspace', exact: true }).click();
  await directPage.getByRole('link', { name: /^\d+ (Accessible projects|Projects)$/ }).click();
  await expect(directPage.getByRole('heading', { name: 'CLI Project' })).toBeVisible();
  await directPage.getByRole('button', { name: 'New project' }).click();
  const memberDialog = directPage.getByRole('dialog', { name: 'Create project' });
  await memberDialog.getByLabel('Name').fill('Direct Member Project');
  await expect(memberDialog.getByLabel('Slug')).toHaveCount(0);
  await memberDialog.getByRole('button', { name: 'Create project' }).click();
  await expect(directPage.getByRole('heading', { name: 'Direct Member Project' })).toBeVisible();
  // A viewer sees no card buttons and opens the board by clicking the project's name.
  const viewerCard = directPage.locator('.project-card').filter({ has: directPage.getByRole('heading', { name: 'CLI Project', exact: true }) });
  await expect(viewerCard.getByRole('button')).toHaveCount(0);
  await clickCardOn(viewerCard, viewerCard.getByRole('heading', { name: 'CLI Project', exact: true }));
  await expect(directPage).toHaveURL(`${baseURL}/projects/${cliProjectID}`);
  await expect(directPage.getByText('You have viewer access.')).toBeVisible();
  await expect(directPage.getByText('Implement project planner', { exact: true })).toBeVisible();
  await expect(directPage.getByRole('button', { name: 'New issue' })).toHaveCount(0);
  const viewerPlanningStatuses = await directPage.evaluate(async (projectId) => {
    const base = `/api/v1/projects/${projectId}`;
    const headers = { 'Content-Type': 'application/json' };
    const [labels, createLabel, createMilestone] = await Promise.all([
      fetch(`${base}/labels`),
      fetch(`${base}/labels`, { method: 'POST', headers, body: JSON.stringify({ name: 'Denied', color: '#3366cc' }) }),
      fetch(`${base}/milestones`, { method: 'POST', headers, body: JSON.stringify({ title: 'Denied target' }) }),
    ]);
    return [labels.status, createLabel.status, createMilestone.status];
  }, cliProjectID);
  expect(viewerPlanningStatuses).toEqual([200, 403, 403]);
  const viewerCreateStatus = await directPage.evaluate(async (projectId) => {
    const response = await fetch(`/api/v1/projects/${projectId}/work-items`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ title: 'Viewer cannot create', description: '', status: 'backlog', priority: 'medium', assigneeId: '' }),
    });
    return response.status;
  }, cliProjectID);
  expect(viewerCreateStatus).toBe(403);

  const teamContext = await browser.newContext({ baseURL });
  const teamPage = await teamContext.newPage();
  await login(teamPage, 'team@s2d.test');
  await teamPage.getByRole('link', { name: 'Teams' }).click();
  await expect(teamPage.getByRole('heading', { name: 'Platform', exact: true })).toBeVisible();
  await expect(teamPage.getByRole('heading', { name: 'Quality', exact: true })).toHaveCount(0);
  await teamPage.getByRole('link', { name: 'Organizations' }).click();
  await teamPage.getByRole('heading', { name: 'Engineering Workspace', exact: true }).click();
  await teamPage.getByRole('link', { name: /^\d+ (Accessible projects|Projects)$/ }).click();
  await expect(teamPage.getByRole('heading', { name: 'CLI Project' })).toBeVisible();
  await expect(teamPage.getByRole('button', { name: 'New project' })).toBeEnabled();
  await teamPage.goto(`/projects/${cliProjectID}`);
  await teamPage.getByRole('button', { name: 'New issue' }).click();
  const editorDialog = teamPage.getByRole('dialog', { name: 'New issue' });
  await editorDialog.getByLabel('Title').fill('Add planner documentation');
  await editorDialog.getByLabel('Status').click();
  await teamPage.getByRole('option', { name: 'Ready', exact: true }).click();
  await editorDialog.getByRole('button', { name: 'Create issue' }).click();
  await expect(editorDialog).toBeHidden();
  await expect(teamPage.getByRole('region', { name: 'Ready' }).getByText('Add planner documentation')).toBeVisible();

  const outsiderContext = await browser.newContext({ baseURL });
  const outsiderPage = await outsiderContext.newPage();
  await login(outsiderPage, 'outsider@s2d.test');
  await outsiderPage.getByRole('link', { name: 'Organizations' }).click();
  await expect(outsiderPage.getByRole('heading', { name: 'No organizations available' })).toBeVisible();
  await outsiderPage.getByRole('link', { name: 'Projects' }).click();
  await expect(outsiderPage.getByText('Organization required')).toBeVisible();
  await expect(outsiderPage.getByRole('button', { name: 'New project' })).toBeDisabled();
  const outsiderCreateStatus = await outsiderPage.evaluate(async (organizationId) => {
    const response = await fetch('/api/v1/projects', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ organizationId, name: 'Denied Project', description: '' }),
    });
    return response.status;
  }, engineeringID);
  expect(outsiderCreateStatus).toBe(403);

  await page.goto(`/organizations/${engineeringID}/members`);
  await page.getByRole('button', { name: 'Remove Direct Member from organization' }).click();
  await expect(page.getByText('project owners must remain organization members')).toBeVisible();
  await expect(page.getByText('direct@s2d.test', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Manage Platform members' }).click();
  dialog = page.getByRole('dialog', { name: 'Team members · Platform' });
  await dialog.getByRole('button', { name: 'Remove Team Member from team' }).click();
  await expect(dialog.getByText('team@s2d.test', { exact: true })).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await teamPage.reload();
  await expect(teamPage.getByText('Project unavailable')).toBeVisible();

  await page.goto(`/organizations/${engineeringID}`);
  page.once('dialog', (confirmation) => confirmation.accept());
  await page.getByRole('button', { name: 'Delete organization' }).click();
  await expect(page.getByText('resource is not empty', { exact: true })).toBeVisible();

  await page.goto(`/projects/${cliProjectID}`);
  await page.getByRole('button', { name: 'Settings' }).click();
  dialog = page.getByRole('dialog', { name: 'Project settings' });
  await dialog.getByLabel('Project owner').click();
  await page.getByRole('option', { name: 'Direct Member · direct@s2d.test', exact: true }).click();
  await dialog.getByRole('button', { name: 'Transfer ownership' }).click();
  await expect(page.getByText('Project ownership transferred', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();

  const webProjectID = await page.evaluate(async () => {
    const result = await (await fetch('/api/v1/projects?q=Web%20Project%20Updated&limit=100')).json() as { projects: Array<{ id: string; slug: string }> };
    return result.projects.find((project) => project.slug === 'web-project-updated')?.id;
  });
  if (!webProjectID) throw new Error('Web Project Updated was not returned by the API');
  await page.goto(`/projects/${webProjectID}`);
  await page.getByRole('button', { name: 'Settings' }).click();
  dialog = page.getByRole('dialog', { name: 'Project settings' });
  page.once('dialog', (confirmation) => confirmation.accept());
  await dialog.getByRole('button', { name: 'Delete project' }).click();
  await expect(page).toHaveURL(/\/projects$/);
  await expect(page.getByText('Project deleted', { exact: true })).toBeVisible();

  const finalProjects = runCLI('projects', 'list');
  expect(finalProjects).toContain('cli-project');
  expect(finalProjects).not.toContain('web-project-updated');
  expect(finalProjects).toContain('direct-member-project');

  const overdueDate = new Date(Date.now() - 2 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
  expect(runCLI('issues', 'create', '--project', 'cli-project', '--title', 'Past due triage', '--status', 'ready', '--due', overdueDate, '--milestone', 'Browser Milestone')).toContain('Created #');
  await page.evaluate(async (projectID) => {
    for (let number = 3; number <= 104; number++) {
      const response = await fetch('/api/v1/projects/' + projectID + '/work-items', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ title: 'Pagination fixture ' + number, status: 'backlog', priority: 'medium' }),
      });
      if (!response.ok) throw new Error('Unable to create issue ' + number + ': ' + response.status);
    }
  }, cliProjectID);
  expect(runCLI('issues', 'list', '--project', 'cli-project')).toContain('#1\tdone');
  expect(runCLI('issues', 'show', '--project', 'cli-project', '--number', '1')).toContain('#1 Bootstrap project tracking from CLI');
  expect(runCLI('issues', 'list', '--project', 'cli-project', '--query', 'Bootstrap')).toContain('#1\tdone');
  await page.goto('/projects/' + cliProjectID);
  const totalIssues = await page.evaluate(async (projectID) => {
    const result = await (await fetch('/api/v1/projects/' + projectID + '/work-items?limit=1')).json() as { page: { total: number } };
    return result.page.total;
  }, cliProjectID);
  expect(totalIssues).toBeGreaterThan(100);
  await expect(page.getByText('Showing 1–50 of ' + totalIssues + ' issues')).toBeVisible();
  await page.getByRole('button', { name: 'Next' }).click();
  await expect(page.getByText('Showing 51–100 of ' + totalIssues + ' issues')).toBeVisible();
  await page.getByRole('button', { name: 'Next' }).click();
  await expect(page.getByText('Showing 101–' + totalIssues + ' of ' + totalIssues + ' issues')).toBeVisible();
  await expect(page.getByText('Bootstrap project tracking from CLI', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Previous' }).click();
  await expect(page.getByText('Showing 51–100 of ' + totalIssues + ' issues')).toBeVisible();
  // A comment's link opens the issue, scrolls to the comment, and focuses it.
  await page.goto(linkedComment.url);
  let linkedDialog = page.getByRole('dialog', { name: 'Issue #1' });
  let linkedArticle = linkedDialog.getByRole('article', { name: `Comment by ${adminName}` }).filter({ hasText: 'Open the issue at this comment' });
  await expect(linkedArticle).toBeFocused();
  await expect(linkedArticle).toBeInViewport();
  // Copy link works from the keyboard, and screen readers hear its confirmation.
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin: baseURL });
  await linkedDialog.getByRole('button', { name: 'Copy link' }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('alert').filter({ hasText: 'Copied the link to issue #1' })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(issueLink);
  // Signed out, the same link leads through sign-in back to the comment.
  const signedOutContext = await browser.newContext();
  const signedOutPage = await signedOutContext.newPage();
  await signedOutPage.goto(linkedComment.url);
  await expect(signedOutPage.getByRole('heading', { name: 'Sign in to your workspace' })).toBeVisible();
  await signedOutPage.getByLabel('Email').fill(adminEmail);
  await signedOutPage.getByLabel('Password').fill(adminPassword);
  await signedOutPage.getByRole('button', { name: 'Sign in' }).click();
  await expect(signedOutPage).toHaveURL(linkedComment.url);
  linkedDialog = signedOutPage.getByRole('dialog', { name: 'Issue #1' });
  linkedArticle = linkedDialog.getByRole('article', { name: `Comment by ${adminName}` }).filter({ hasText: 'Open the issue at this comment' });
  await expect(linkedArticle).toBeFocused();
  // Sign this browser out, so the account's session list below shows only the main one.
  expect((await signedOutPage.request.post('/api/v1/auth/logout')).status()).toBe(204);
  await signedOutContext.close();

  await page.goto('/projects/' + cliProjectID + '/issues/1');
  await expect(page.getByRole('dialog', { name: 'Issue #1' })).toBeVisible();
  await page.goto('/projects/' + cliProjectID);
  await page.getByLabel('Search issues').fill('Bootstrap project tracking from CLI');
  await expect(page.getByText('Showing 1–1 of 1 issues')).toBeVisible();
  await expect(page.getByText('Bootstrap project tracking from CLI', { exact: true })).toBeVisible();
  await page.goto('/projects/' + cliProjectID);
  await page.getByText('List', { exact: true }).click();
  await page.getByRole('button', { name: 'Next' }).click();
  await expect(page.getByText('Showing 51–100 of ' + totalIssues + ' issues')).toBeVisible();
  await page.getByRole('textbox', { name: 'Filter by status' }).click();
  await page.getByRole('option', { name: 'Done', exact: true }).click();
  await expect(page.getByText('Showing 1–1 of 1 issues')).toBeVisible();
  await expect(page.getByRole('button', { name: '#1 · Bootstrap project tracking from CLI' })).toBeVisible();

  await page.goto('/projects/' + cliProjectID);
  await expect(page.getByRole('button', { name: /Browser Milestone · 2 open · 0 done/ })).toBeVisible();
  await expect(page.getByRole('button', { name: /Release One · 0 open · 1 done/ })).toBeVisible();
  await page.getByRole('button', { name: /Browser Milestone · 2 open · 0 done/ }).click();
  await expect(page.getByText('Showing 1–2 of 2 issues')).toBeVisible();
  await page.getByRole('textbox', { name: 'Filter by due date' }).click();
  await page.getByRole('option', { name: 'Overdue', exact: true }).click();
  await expect(page.getByText('Showing 1–1 of 1 issues')).toBeVisible();
  await expect(page.getByText('Past due triage', { exact: true })).toBeVisible();
  await expect(page.getByText(/^Overdue /)).toBeVisible();
  await page.getByText('List', { exact: true }).click();
  await expect(page.getByRole('columnheader', { name: 'Due' })).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'Past due triage' }).getByText(/^Overdue /)).toBeVisible();
  await page.getByRole('button', { name: 'Clear' }).click();
  await page.getByRole('button', { name: /Release One · 0 open · 1 done/ }).click();
  await expect(page.getByText('Showing 1–1 of 1 issues')).toBeVisible();

  // The label filter works from the keyboard and applies to the whole project.
  await page.goto('/projects/' + cliProjectID);
  const labelFilter = page.getByRole('textbox', { name: 'Filter by label' });
  await labelFilter.focus();
  await page.keyboard.type('Feat');
  // Choose an option once the list shows it, as a person would: keys pressed
  // sooner can outrun the list's own setup and be lost.
  await expect(page.getByRole('option', { name: 'Feature', exact: true })).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(labelFilter).toHaveValue('Feature');
  await expect(page.getByText('Showing 1–1 of 1 issues')).toBeVisible();
  await expect(page.getByText('Bootstrap project tracking from CLI', { exact: true })).toBeVisible();
  await labelFilter.focus();
  await page.keyboard.press('Control+A');
  await page.keyboard.type('No labels');
  await expect(page.getByRole('option', { name: 'No labels', exact: true })).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(labelFilter).toHaveValue('No labels');
  const unlabeled = await page.evaluate(async (projectID) => {
    const result = await (await fetch('/api/v1/projects/' + projectID + '/work-items?label=none&limit=1')).json() as { page: { total: number } };
    return result.page.total;
  }, cliProjectID);
  expect(unlabeled).toBeGreaterThan(50);
  expect(unlabeled).toBeLessThan(totalIssues);
  await expect(page.getByText('Showing 1–50 of ' + unlabeled + ' issues')).toBeVisible();
  await page.getByRole('button', { name: 'Clear' }).click();
  await expect(labelFilter).toHaveValue('');

  // Saving the dialog after someone else changed another field keeps both changes.
  const issueOne = () => JSON.parse(runCLI('issues', 'show', '--project', 'cli-project', '--number', '1', '--json')).item as { priority: string; acceptanceNotes: string; version: number };
  await page.goto('/projects/' + cliProjectID + '/issues/1');
  let conflictDialog = page.getByRole('dialog', { name: 'Issue #1' });
  await expect(conflictDialog.getByRole('textbox', { name: /^Title/ })).toHaveValue('Bootstrap project tracking from CLI');
  const openedVersion = issueOne().version;
  expect(JSON.parse(runCLI('issues', 'update', '--project', 'cli-project', '--number', '1', '--priority', 'urgent', '--json')).item.version).toBe(openedVersion + 1);
  await conflictDialog.getByLabel('Acceptance notes').fill('Browser and CLI changes both kept');
  await conflictDialog.getByRole('button', { name: 'Save issue' }).click();
  await expect(conflictDialog).toBeHidden();
  expect(issueOne()).toMatchObject({ priority: 'urgent', acceptanceNotes: 'Browser and CLI changes both kept', version: openedVersion + 2 });

  // After someone else changed the same field, the dialog shows the conflict and keeps the draft.
  await page.goto('/projects/' + cliProjectID + '/issues/1');
  conflictDialog = page.getByRole('dialog', { name: 'Issue #1' });
  await expect(conflictDialog.getByLabel('Acceptance notes')).toHaveValue('Browser and CLI changes both kept');
  runCLI('issues', 'update', '--project', 'cli-project', '--number', '1', '--acceptance-notes', 'Rewritten from the CLI');
  await conflictDialog.getByLabel('Acceptance notes').fill('Rewritten in the browser');
  await conflictDialog.getByRole('button', { name: 'Save issue' }).click();
  await expect(conflictDialog.getByText('Acceptance notes changed since you opened it. Your draft is kept.')).toBeVisible();
  await expect(conflictDialog.getByLabel('Acceptance notes')).toHaveValue('Rewritten in the browser');
  await expect(conflictDialog.getByRole('button', { name: 'Save issue' })).toBeDisabled();
  expect(issueOne().acceptanceNotes).toBe('Rewritten from the CLI');
  await conflictDialog.getByRole('button', { name: 'Overwrite with my changes' }).click();
  await expect(conflictDialog).toBeHidden();
  expect(issueOne()).toMatchObject({ acceptanceNotes: 'Rewritten in the browser', priority: 'urgent' });

  // Discarding the draft shows the other person's text.
  await page.goto('/projects/' + cliProjectID + '/issues/1');
  conflictDialog = page.getByRole('dialog', { name: 'Issue #1' });
  await expect(conflictDialog.getByLabel('Acceptance notes')).toHaveValue('Rewritten in the browser');
  runCLI('issues', 'update', '--project', 'cli-project', '--number', '1', '--acceptance-notes', 'Kept from the CLI');
  await conflictDialog.getByLabel('Acceptance notes').fill('Discarded browser draft');
  await conflictDialog.getByRole('button', { name: 'Save issue' }).click();
  await conflictDialog.getByRole('button', { name: 'Discard my changes' }).click();
  await expect(conflictDialog.getByLabel('Acceptance notes')).toHaveValue('Kept from the CLI');
  await page.keyboard.press('Escape');
  await expect(conflictDialog).toBeHidden();
  expect(issueOne().acceptanceNotes).toBe('Kept from the CLI');

  const disposable = runCLI('issues', 'create', '--project', 'cli-project', '--title', 'Disposable CLI issue');
  const disposableNumber = disposable.match(/Created #(\d+)/)?.[1];
  if (!disposableNumber) throw new Error(`Could not read created issue number: ${disposable}`);
  const unconfirmedDelete = runCLIFailure('issues', 'delete', '--project', 'cli-project', '--number', disposableNumber);
  expect(unconfirmedDelete.status).not.toBe(0);
  expect(unconfirmedDelete.output).toContain('--confirm');
  expect(runCLI('issues', 'delete', '--project', 'cli-project', '--number', disposableNumber, '--confirm')).toContain(`Deleted #${disposableNumber} Disposable CLI issue`);
  expect(runCLIFailure('issues', 'show', '--project', 'cli-project', '--number', disposableNumber, '--json').status).not.toBe(0);
  expect(JSON.parse(runCLI('issues', 'list', '--project', 'cli-project', '--json'))).not.toContainEqual(expect.objectContaining({ title: 'Disposable CLI issue' }));
  const afterDeletion = runCLI('issues', 'create', '--project', 'cli-project', '--title', 'Post-deletion numbering check');
  const afterDeletionNumber = Number(afterDeletion.match(/Created #(\d+)/)?.[1]);
  expect(afterDeletionNumber).toBe(Number(disposableNumber) + 1);

  const recoveredMemberPassword = 'replacement secure password';
  await page.goto('/admin');
  await page.getByRole('tab', { name: 'Users' }).click();
  const directMemberRow = page.getByRole('row').filter({ hasText: 'direct@s2d.test' });
  await directMemberRow.getByRole('button', { name: 'Reset password' }).click();
  dialog = page.getByRole('dialog', { name: 'Reset password · Direct Member' });
  await dialog.getByLabel('Temporary password', { exact: true }).fill(recoveredMemberPassword);
  await dialog.getByLabel('Confirm temporary password', { exact: true }).fill(recoveredMemberPassword);
  await dialog.getByRole('button', { name: 'Reset password' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText(/Password reset for Direct Member/)).toBeVisible();

  await directPage.reload();
  await expect(directPage.getByRole('heading', { name: 'Sign in to your workspace' })).toBeVisible();
  await directPage.getByLabel('Email').fill('direct@s2d.test');
  await directPage.getByLabel('Password').fill(memberPassword);
  await directPage.getByRole('button', { name: 'Sign in' }).click();
  await expect(directPage.getByRole('alert')).toContainText(/invalid email or password/i);
  await directPage.getByLabel('Password').fill(recoveredMemberPassword);
  await directPage.getByRole('button', { name: 'Sign in' }).click();
  await expect(directPage.getByRole('button', { name: /Direct Member/ })).toBeVisible();

  await page.reload();
  await page.getByRole('tab', { name: 'Audit log' }).click();
  await page.getByLabel('Search audit events').fill('password_reset');
  await page.getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page.getByText('user.password_reset', { exact: true })).toBeVisible();

  await outsiderContext.close();
  await teamContext.close();
  await directContext.close();

  await page.getByRole('button', { name: new RegExp(adminName) }).click();
  await page.getByRole('menuitem', { name: 'Account settings' }).click();
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Active sessions' })).toBeVisible();
  await expect(page.getByText('Manage your identity, password, and signed-in devices.', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Review browser and CLI access to your account.', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Web browser', { exact: true })).toBeVisible();
  await expect(page.getByText('s2d CLI', { exact: true })).toBeVisible();
  await expect(page.getByText('Current', { exact: true })).toBeVisible();

  const updatedAdminName = `${adminName} Updated`;
  await page.getByRole('textbox', { name: /Display name/ }).fill(updatedAdminName);
  await page.getByRole('button', { name: 'Save profile' }).click();
  await expect(page.getByText('Account profile updated')).toBeVisible();
  await expect(page.getByRole('button', { name: new RegExp(updatedAdminName) })).toBeVisible();

  await page.getByLabel('Current password').fill(adminPassword);
  await page.getByLabel('New password', { exact: true }).fill(rotatedAdminPassword);
  await page.getByLabel('Confirm new password').fill(rotatedAdminPassword);
  await page.getByRole('button', { name: 'Update password' }).click();
  await expect(page.getByText('Password updated; other sessions were signed out')).toBeVisible();
  await expect(page.getByText('s2d CLI', { exact: true })).toHaveCount(0);
  const revokedCLI = runCLIFailure('whoami');
  expect(revokedCLI.status).not.toBe(0);
  expect(revokedCLI.output).toMatch(/401|unauthorized|session is invalid or expired/i);

  await page.getByRole('button', { name: new RegExp(updatedAdminName) }).click();
  await page.getByRole('menuitem', { name: 'Sign out' }).click();
  await expect(page.getByRole('heading', { name: 'Sign in to your workspace' })).toBeVisible();
  await page.getByLabel('Email').fill(adminEmail);
  await page.getByLabel('Password').fill(adminPassword);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('alert')).toContainText(/invalid email or password/i);
  await page.getByLabel('Password').fill(rotatedAdminPassword);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: new RegExp(updatedAdminName) })).toBeVisible();

  const laterOrganization = 'ZZZ Later Page Organization';
  const organizationPages = await page.evaluate(async (laterName) => {
    for (let index = 0; index < 50; index += 1) {
      const response = await fetch('/api/v1/admin/organizations', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: `Paged Organization ${String(index).padStart(2, '0')}` }) });
      if (!response.ok) throw new Error(`Unable to seed organization ${index}`);
    }
    const response = await fetch('/api/v1/admin/organizations', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: laterName }) });
    if (!response.ok) throw new Error('Unable to seed later-page organization');
    const first = await (await fetch('/api/v1/organizations')).json() as { organizations: Array<{ name: string }>; page: { total: number; nextCursor?: string } };
    return { total: first.page.total, next: Boolean(first.page.nextCursor), firstPageHasLater: first.organizations.some((organization) => organization.name === laterName) };
  }, laterOrganization);
  expect(organizationPages.total).toBeGreaterThan(50);
  expect(organizationPages.next).toBe(true);
  expect(organizationPages.firstPageHasLater).toBe(false);
  await page.goto('/organizations');
  await expect(page.getByRole('heading', { name: laterOrganization })).toBeVisible();
  await page.getByRole('heading', { name: laterOrganization }).click();
  await expect(page.getByRole('heading', { name: laterOrganization })).toBeVisible();
});
