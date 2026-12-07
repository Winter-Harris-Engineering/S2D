import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { execFileSync, spawn, spawnSync } from 'node:child_process';

const password = 'sso fixture correct horse battery';
const baseURL = process.env.S2D_E2E_SSO_URL;
test.use({ baseURL });

async function passwordLogin(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Email', { exact: true }).fill('admin@sso.test');
  await page.getByLabel('Password', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  await expect(page.getByRole('button', { name: /SSO Administrator/ })).toBeVisible();
}

async function approve(page: Page, identity = 'new', authority = 'login.microsoftonline.us') {
  await expect(page.getByRole('heading', { name: 'Signed test identity provider' })).toBeVisible();
  const url = new URL(page.url());
  expect(url.searchParams.get('authority')).toBe(authority);
  expect(url.searchParams.get('scope')).toBe('openid profile email');
  expect(url.searchParams.get('code_challenge_method')).toBe('S256');
  expect(url.searchParams.get('nonce')).toBeTruthy();
  await page.getByLabel('Test account').selectOption(identity);
  await page.getByRole('button', { name: 'Approve sign-in' }).click();
}

test('Microsoft and GitHub configuration, sign-in, linking, CLI login and access boundaries', async ({ page, browser }, testInfo) => {
  if (!baseURL || !process.env.S2D_E2E_SSO_METADATA) throw new Error('Run scripts/e2e.sh to start the isolated signed SSO fixture');
  const metadata = JSON.parse(readFileSync(process.env.S2D_E2E_SSO_METADATA, 'utf8')) as { tenantID: string; clientID: string; providerURL: string; setupToken: string };
  await page.goto('/');
  await page.getByLabel('Setup token').fill(metadata.setupToken);
  await page.getByLabel('Display name').fill('SSO Administrator');
  await page.getByLabel('Email').fill('admin@sso.test');
  await page.getByLabel('Password', { exact: true }).fill(password);
  await page.getByLabel('Confirm password', { exact: true }).fill(password);
  await page.getByRole('button', { name: 'Initialize s2d' }).click();
  await expect(page.getByRole('button', { name: 'SSO Administrator' })).toBeVisible();
  const adminBefore = await (await page.request.get('/api/v1/me')).json();
  await page.getByRole('link', { name: 'Administration', exact: true }).click();
  await page.getByRole('link', { name: 'SSO Configuration', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'SSO Configuration', exact: true })).toBeVisible();
  await expect(page.getByLabel('Redirect URI')).toHaveValue(baseURL + '/api/v1/auth/entra/callback');
  await expect(page.getByText('Assignment required?', { exact: true })).toBeVisible();
  const cloud = page.getByRole('combobox', { name: 'Azure cloud' });
  await expect(cloud).toHaveValue('public');
  expect(await cloud.evaluate((element) => Boolean(element.compareDocumentPosition(document.querySelector('input[required]')!) & Node.DOCUMENT_POSITION_FOLLOWING))).toBe(true);
  await cloud.focus();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Tab');
  await expect(cloud).toHaveValue('usgovernment');
  await expect(page.getByRole('link', { name: 'Azure US Government (GCC High / DoD) portal' })).toHaveAttribute('href', 'https://portal.azure.us');
  await page.getByLabel('Directory (tenant) ID').fill(metadata.tenantID);
  await page.getByLabel('Application (client) ID').fill(metadata.clientID);
  await page.getByLabel('Client secret value').fill('fixture-client-secret-only');
  await page.getByLabel('Enable Microsoft sign-in').check();
  const saved = page.waitForResponse((response) => response.url().endsWith('/api/v1/admin/sso') && response.request().method() === 'PUT');
  await page.getByRole('button', { name: 'Save configuration' }).click();
  const settings = await (await saved).json();
  expect(settings.configuration.cloud).toBe('usgovernment');
  expect(settings.secretConfigured).toBe(true);
  expect(settings.secretAvailable).toBe(true);
  expect(JSON.stringify(settings)).not.toContain('fixture-client-secret-only');
  await expect(page.getByLabel('Client secret value')).toHaveValue('');
  await expect(page.getByText('Enabled', { exact: true })).toBeVisible();
  await page.reload();
  await expect(cloud).toHaveValue('usgovernment');
  await page.screenshot({ path: testInfo.outputPath('sso-configuration-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath('sso-configuration-mobile.png'), fullPage: true, animations: 'disabled' });
  await page.setViewportSize({ width: 1280, height: 900 });

  // Retire a real password account through the Users UI before fresh SSO.
  const retired = await (await page.request.post('/api/v1/admin/users', { data: { displayName: 'Old Developer', email: 'new@sso.test', password, role: 'user' } })).json();
  expect(retired.user.id).toBeTruthy();
  const org = await (await page.request.post('/api/v1/admin/organizations', { data: { name: 'Retained work' } })).json();
  expect((await page.request.put(`/api/v1/admin/organizations/${org.organization.id}/members/${retired.user.id}`)).status()).toBe(204);
  const project = await (await page.request.post('/api/v1/projects', { data: { name: 'Retained history', organizationId: org.organization.id } })).json();
  const projectPath = `/api/v1/projects/${project.project.id}`;
  expect((await page.request.put(`${projectPath}/members/${retired.user.id}`, { data: { role: 'editor' } })).status()).toBe(204);
  const oldContext = await browser.newContext({ baseURL });
  const old = await oldContext.newPage();
  expect((await old.request.post('/api/v1/auth/login', { data: { email: 'new@sso.test', password } })).status()).toBe(200);
  const issue = await (await old.request.post(`${projectPath}/work-items`, { data: { title: 'Keep authored work', description: 'History survives account deletion', assigneeId: retired.user.id } })).json();
  expect((await old.request.post(`${projectPath}/work-items/${issue.item.id}/comments`, { data: { body: 'Keep this discussion' } })).status()).toBe(201);
  const cli = process.env.S2D_E2E_CLI;
  if (!cli) throw new Error('The built S2D_E2E_CLI is required');
  const retiredEnv = { ...process.env, S2D_CONFIG: join(dirname(process.env.S2D_E2E_SSO_METADATA), 'retired-cli.json') };
  execFileSync(cli, ['server', baseURL], { env: retiredEnv });
  const oldLogin = spawn(cli, ['login', '--no-browser'], { env: retiredEnv });
  let oldOutput = '';
  oldLogin.stdout.on('data', (chunk: Buffer) => { oldOutput += chunk.toString(); });
  oldLogin.stderr.on('data', (chunk: Buffer) => { oldOutput += chunk.toString(); });
  try {
    await expect.poll(() => oldOutput.match(/code ([A-Z0-9]{4}-[A-Z0-9]{4})/)?.[1]).toBeTruthy();
    const code = oldOutput.match(/code ([A-Z0-9]{4}-[A-Z0-9]{4})/)![1];
    await old.goto('/device?code=' + encodeURIComponent(code));
    await old.getByRole('button', { name: 'Authorize device' }).click();
    await expect.poll(() => oldLogin.exitCode, { timeout: 15_000 }).toBe(0);
    expect(JSON.parse(execFileSync(cli, ['whoami', '--json'], { env: retiredEnv, encoding: 'utf8' })).id).toBe(retired.user.id);
  } finally { if (oldLogin.exitCode === null) oldLogin.kill(); }
  await page.goto('/admin');
  const ownRow = page.getByRole('row').filter({ hasText: 'admin@sso.test' });
  await ownRow.getByRole('button', { name: 'Delete user' }).click();
  let deletion = page.getByRole('dialog', { name: 'Delete user' });
  await deletion.getByRole('button', { name: 'Delete user', exact: true }).click();
  await expect(deletion.getByRole('alert')).toContainText('you cannot delete the account you are signed in with');
  await deletion.getByRole('button', { name: 'Cancel' }).click();
  const retiredRow = page.getByRole('row').filter({ hasText: 'new@sso.test' });
  await retiredRow.getByRole('button', { name: 'Delete user' }).click();
  deletion = page.getByRole('dialog', { name: 'Delete user' });
  await expect(deletion).toContainText('Old Developer');
  await expect(deletion.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await page.screenshot({ path: testInfo.outputPath('delete-user-desktop.png'), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: testInfo.outputPath('delete-user-mobile.png'), fullPage: true });
  await page.keyboard.press('Escape');
  await expect(deletion).toHaveCount(0);
  expect((await old.request.get('/api/v1/me')).status()).toBe(200);
  await page.setViewportSize({ width: 1280, height: 900 });
  await retiredRow.getByRole('button', { name: 'Delete user' }).click();
  await deletion.getByRole('button', { name: 'Delete user', exact: true }).click();
  await expect(deletion).toHaveCount(0);
  await expect(retiredRow).toHaveCount(0);
  expect((await old.request.get('/api/v1/me')).status()).toBe(401);
  expect((await old.request.post('/api/v1/auth/login', { data: { email: 'new@sso.test', password } })).status()).toBe(401);
  expect(spawnSync(cli, ['whoami'], { env: retiredEnv, encoding: 'utf8' }).status).not.toBe(0);
  await oldContext.close();
  await page.goto(`/projects/${project.project.id}/issues/1`);
  await expect(page.getByRole('dialog').getByText('Keep this discussion')).toBeVisible();
  await expect(page.getByRole('dialog').getByText('Deleted user', { exact: true })).toHaveCount(2);

  const developerContext = await browser.newContext({ baseURL });
  const developer = await developerContext.newPage();
  await developer.goto('/login');
  await developer.getByRole('link', { name: 'Sign in with Microsoft' }).click();
  await approve(developer);
  await expect(developer.getByRole('button', { name: 'New Developer' })).toBeVisible();
  const created = await (await developer.request.get('/api/v1/me')).json();
  expect(created.user.id).not.toBe(retired.user.id);
  expect(created.user).toMatchObject({ role: 'user', email: 'new@sso.test', displayName: 'New Developer' });
  expect((await (await developer.request.get('/api/v1/organizations')).json()).organizations).toEqual([]);
  expect((await (await developer.request.get('/api/v1/projects')).json()).projects).toEqual([]);
  expect((await developer.request.get('/api/v1/admin/sso')).status()).toBe(403);
  expect((await developer.request.put('/api/v1/admin/sso', { data: settings.configuration })).status()).toBe(403);
  await developer.goto('/account');
  await expect(developer.getByText('Connected', { exact: true })).toBeVisible();
  await expect(developer.getByLabel('Current password')).toHaveCount(0);
  await developer.request.post('/api/v1/auth/logout');
  await developer.goto('/login');
  await developer.getByRole('link', { name: 'Sign in with Microsoft' }).click();
  await approve(developer, 'renamed');
  await expect(developer.getByRole('button', { name: 'Renamed Developer' })).toBeVisible();
  const returning = await (await developer.request.get('/api/v1/me')).json();
  expect(returning.user).toMatchObject({ id: created.user.id, role: 'user', email: 'renamed@sso.test' });
  await developer.request.post('/api/v1/auth/logout');

  // Access is restored only by an explicit local administrator grant.
  expect((await page.request.put(`/api/v1/admin/organizations/${org.organization.id}/members/${created.user.id}`)).status()).toBe(204);
  expect((await page.request.put(`${projectPath}/members/${created.user.id}`, { data: { role: 'viewer' } })).status()).toBe(204);
  const cliEnv = { ...process.env, S2D_CONFIG: join(dirname(process.env.S2D_E2E_SSO_METADATA), 'sso-cli.json') };
  execFileSync(cli, ['server', baseURL], { env: cliEnv, encoding: 'utf8' });
  const login = spawn(cli, ['login', '--no-browser'], { env: cliEnv });
  let output = '';
  login.stdout.on('data', (chunk: Buffer) => { output += chunk.toString(); });
  login.stderr.on('data', (chunk: Buffer) => { output += chunk.toString(); });
  try {
    await expect.poll(() => output.match(/code ([A-Z0-9]{4}-[A-Z0-9]{4})/)?.[1]).toBeTruthy();
    const code = output.match(/code ([A-Z0-9]{4}-[A-Z0-9]{4})/)![1];
    await developer.goto('/device?code=' + encodeURIComponent(code));
    await developer.getByRole('link', { name: 'Sign in with Microsoft' }).click();
    await approve(developer, 'renamed');
    await expect(developer.getByRole('heading', { name: 'Authorize the CLI' })).toBeVisible();
    await expect(developer.getByLabel('Device code')).toHaveValue(code);
    await developer.getByRole('button', { name: 'Authorize device' }).click();
    await expect(developer.getByRole('heading', { name: 'Device authorized' })).toBeVisible();
    await expect.poll(() => login.exitCode, { timeout: 15_000 }).toBe(0);
    const identity = JSON.parse(execFileSync(cli, ['whoami', '--json'], { env: cliEnv, encoding: 'utf8' }));
    expect(identity).toMatchObject({ id: created.user.id, email: 'renamed@sso.test', role: 'user' });
  } finally { if (login.exitCode === null) login.kill(); }
  const retained = JSON.parse(execFileSync(cli, ['issues', 'show', '--project', project.project.id, '--number', '1', '--json'], { env: cliEnv, encoding: 'utf8' }));
  expect(retained.item).toMatchObject({ number: 1, title: 'Keep authored work', creatorId: '' });
  expect(retained.comments[0]).toMatchObject({ body: 'Keep this discussion', author: { id: '', displayName: 'Deleted user' } });
  expect(retained.activity[0].actor.displayName).toBe('Deleted user');
  expect(execFileSync(cli, ['issues', 'show', '--project', project.project.id, '--number', '1'], { env: cliEnv, encoding: 'utf8' })).toContain('Deleted user');
  await developer.request.post('/api/v1/auth/logout');

  for (const failure of ['deny', 'missing', 'tamper', 'admin']) {
    await developer.goto('/login');
    await developer.getByRole('link', { name: 'Sign in with Microsoft' }).click();
    if (failure === 'deny') await developer.getByRole('button', { name: 'Deny sign-in' }).click();
    else if (failure === 'tamper') await developer.getByRole('button', { name: 'Tamper state' }).click();
    else await approve(developer, failure);
    const expectedError = { deny: 'denied', missing: 'profile', tamper: 'expired', admin: 'conflict' }[failure];
    await expect(developer).toHaveURL(new RegExp(`/login\\?ssoError=${expectedError}$`));
    await expect(developer.getByRole('alert')).toBeVisible();
    expect(await developer.locator('body').innerText()).not.toContain('private provider diagnostic');
    expect((await developer.request.get('/api/v1/me')).status()).toBe(401);
  }

  // The same email cannot silently take over the administrator. Linking needs
  // the local password and the browser session that began this flow.
  await page.goto('/account');
  await page.getByLabel('Password to connect Microsoft').fill('incorrect');
  await page.getByRole('button', { name: 'Connect Microsoft account' }).click();
  await expect(page.getByText(/Confirm your current password/)).toBeVisible();
  await page.getByLabel('Password to connect Microsoft').fill(password);
  await page.getByRole('button', { name: 'Connect Microsoft account' }).click();
  await approve(page, 'admin');
  await expect(page).toHaveURL(baseURL + '/account');
  await expect(page.getByText('Connected', { exact: true })).toBeVisible();
  expect((await (await page.request.get('/api/v1/me')).json()).user.id).toBe(adminBefore.user.id);
  await page.request.post('/api/v1/auth/logout');
  await page.goto('/login');
  await page.getByRole('link', { name: 'Sign in with Microsoft' }).click();
  await approve(page, 'admin');
  await expect(page.getByRole('button', { name: 'SSO Administrator' })).toBeVisible();
  expect((await (await page.request.get('/api/v1/me')).json()).user.role).toBe('admin');
  await page.request.post('/api/v1/auth/logout');
  await passwordLogin(page);

  // Disable an SSO user through the actual administrator API, then deny the
  // already-linked provider identity instead of recreating it.
  expect((await page.request.patch('/api/v1/admin/users/' + created.user.id, { data: { role: 'user', disabled: true } })).ok()).toBe(true);
  const revokedCLI = spawnSync(cli, ['whoami'], { env: cliEnv, encoding: 'utf8' });
  expect(revokedCLI.status).not.toBe(0);
  await developer.goto('/login');
  await developer.getByRole('link', { name: 'Sign in with Microsoft' }).click();
  await approve(developer, 'renamed');
  await expect(developer).toHaveURL(/ssoError=denied$/);

  // Switch the same installation through the other supported clouds. Each
  // provider issues a distinct identity and the real verifier checks its issuer.
  for (const [value, authority, portal] of [
    ['public', 'login.microsoftonline.com', 'https://portal.azure.com'],
    ['china', 'login.partner.microsoftonline.cn', 'https://portal.azure.cn'],
  ]) {
    await page.goto('/admin/sso');
    await cloud.selectOption(value);
    await expect(page.locator(`a[href="${portal}"]`)).toBeVisible();
    await expect(page.getByLabel('Client secret value')).toHaveAttribute('placeholder', 'Paste the secret value');
    await page.getByRole('button', { name: 'Save configuration' }).click();
    await expect(page.getByRole('alert')).toContainText('replacement secret');
    await page.getByLabel('Client secret value').fill('fixture-client-secret-only');
    const savedCloud = page.waitForResponse((response) => response.url().endsWith('/api/v1/admin/sso') && response.request().method() === 'PUT');
    await page.getByRole('button', { name: 'Save configuration' }).click();
    expect((await (await savedCloud).json()).configuration.cloud).toBe(value);
    await expect(page.getByLabel('Client secret value')).toHaveValue('');
    await page.reload();
    await expect(cloud).toHaveValue(value);
    await developer.goto('/login');
    await developer.getByRole('link', { name: 'Sign in with Microsoft' }).click();
    await approve(developer, 'new', authority);
    const otherUser = await (await developer.request.get('/api/v1/me')).json();
    expect(otherUser.user.email).toBe('new@' + authority);
    expect(otherUser.user.id).not.toBe(created.user.id);
    expect((await (await developer.request.get('/api/v1/projects')).json()).projects).toEqual([]);
    await developer.request.post('/api/v1/auth/logout');
  }

  await page.goto('/admin/sso');
  await page.getByLabel('Enable Microsoft sign-in').uncheck();
  await page.getByRole('button', { name: 'Save configuration' }).click();
  await expect(page.getByRole('heading', { name: 'Microsoft Entra ID' }).locator('..').getByText('Disabled', { exact: true })).toBeVisible();
  await developer.goto('/login');
  await expect(developer.getByRole('link', { name: 'Sign in with Microsoft' })).toHaveCount(0);
  await page.request.post('/api/v1/auth/logout');
  await passwordLogin(page);
  const requests = await (await page.request.get(metadata.providerURL + '/requests')).json() as string[];
  expect(requests).toContain('/token');
  expect(requests).toContain('/keys');
  expect(requests.every((path) => ['/authorize', '/token', '/keys', '/' + metadata.tenantID + '/v2.0/.well-known/openid-configuration'].includes(path))).toBe(true);

  const routeGitHub = async (target: Page) => {
    await target.route('**/api/v1/auth/github/start?**', async (route) => {
      const response = await route.fetch({ maxRedirects: 0 });
      const authorize = new URL(response.headers()['location']);
      const fixture = new URL('/github/authorize', metadata.providerURL);
      fixture.search = authorize.search;
      fixture.searchParams.set('authority', authorize.host);
      await route.fulfill({ response, headers: { ...response.headers(), location: fixture.toString() } });
    });
    await target.route('**/login/oauth/authorize?**', async (route) => {
      const authorize = new URL(route.request().url());
      const fixture = new URL('/github/authorize', metadata.providerURL);
      fixture.search = authorize.search;
      fixture.searchParams.set('authority', authorize.host);
      await route.fulfill({ status: 302, headers: { Location: fixture.toString() }, body: '' });
    });
  };
  await routeGitHub(developer);
  await routeGitHub(page);
  await page.goto('/admin/sso');
  await expect(page.getByLabel('GitHub callback URL')).toHaveValue(baseURL + '/api/v1/auth/github/callback');
  await expect(page.getByRole('combobox', { name: 'GitHub service' })).toHaveValue('public');
  await page.getByLabel('GitHub OAuth client ID').fill('Iv1.fixture');
  await page.getByLabel('GitHub OAuth client secret').fill('fixture-client-secret-only');
  await page.getByLabel('Enable GitHub sign-in').check();
  const githubSaved = page.waitForResponse((response) => response.url().endsWith('/api/v1/admin/github-sso') && response.request().method() === 'PUT');
  await page.getByRole('button', { name: 'Save GitHub configuration' }).click();
  const githubSettings = await (await githubSaved).json();
  expect(githubSettings.configuration.mode).toBe('public');
  expect(githubSettings.secretAvailable).toBe(true);
  expect(JSON.stringify(githubSettings)).not.toContain('fixture-client-secret-only');
  await expect(page.getByLabel('GitHub OAuth client secret')).toHaveValue('');
  await developer.goto('/login');
  await developer.getByRole('link', { name: 'Sign in with GitHub' }).click();
  await expect(developer.getByRole('heading', { name: 'GitHub test identity provider' })).toBeVisible();
  expect(new URL(developer.url()).searchParams.get('scope')).toBe('read:user user:email');
  await developer.getByRole('button', { name: 'Approve GitHub sign-in' }).click();
  await expect(developer.getByRole('button', { name: 'GitHub Developer' })).toBeVisible();
  const githubUser = (await (await developer.request.get('/api/v1/me')).json()).user;
  expect(githubUser).toMatchObject({ role: 'user', email: 'github@sso.test' });
  expect((await (await developer.request.get('/api/v1/projects')).json()).projects).toEqual([]);
  expect((await developer.request.get('/api/v1/admin/github-sso')).status()).toBe(403);
  await developer.goto('/account');
  await expect(developer.getByRole('heading', { name: 'GitHub sign-in' })).toBeVisible();
  await expect(developer.getByText('Connected', { exact: true })).toBeVisible();

  const githubCLIEnv = { ...process.env, S2D_CONFIG: join(dirname(process.env.S2D_E2E_SSO_METADATA), 'github-cli.json') };
  execFileSync(cli, ['server', baseURL], { env: githubCLIEnv });
  const githubLogin = spawn(cli, ['login', '--no-browser'], { env: githubCLIEnv });
  let githubOutput = '';
  githubLogin.stdout.on('data', (chunk: Buffer) => { githubOutput += chunk.toString(); });
  githubLogin.stderr.on('data', (chunk: Buffer) => { githubOutput += chunk.toString(); });
  try {
    await expect.poll(() => githubOutput.match(/code ([A-Z0-9]{4}-[A-Z0-9]{4})/)?.[1]).toBeTruthy();
    const code = githubOutput.match(/code ([A-Z0-9]{4}-[A-Z0-9]{4})/)![1];
    await developer.request.post('/api/v1/auth/logout');
    await developer.goto('/device?code=' + encodeURIComponent(code));
    await developer.getByRole('link', { name: 'Sign in with GitHub' }).click();
    await developer.getByRole('button', { name: 'Approve GitHub sign-in' }).click();
    await expect(developer.getByRole('heading', { name: 'Authorize the CLI' })).toBeVisible();
    await developer.getByRole('button', { name: 'Authorize device' }).click();
    await expect.poll(() => githubLogin.exitCode, { timeout: 15_000 }).toBe(0);
    expect(JSON.parse(execFileSync(cli, ['whoami', '--json'], { env: githubCLIEnv, encoding: 'utf8' }))).toMatchObject({ id: githubUser.id, email: 'github@sso.test', role: 'user' });
  } finally { if (githubLogin.exitCode === null) githubLogin.kill(); }
  await developer.request.post('/api/v1/auth/logout');

  for (const [choice, error] of [['deny', 'denied'], ['unverified', 'profile'], ['admin', 'conflict']] as const) {
    await developer.goto('/login');
    await developer.getByRole('link', { name: 'Sign in with GitHub' }).click();
    if (choice === 'deny') await developer.getByRole('button', { name: 'Deny GitHub sign-in' }).click();
    else {
      await developer.getByLabel('GitHub test account').selectOption(choice);
      await developer.getByRole('button', { name: 'Approve GitHub sign-in' }).click();
    }
    await expect(developer).toHaveURL(new RegExp(`githubError=${error}$`));
    await expect(developer.getByRole('alert')).toBeVisible();
    expect((await developer.request.get('/api/v1/me')).status()).toBe(401);
  }

  await page.goto('/account');
  await page.getByLabel('Password to connect GitHub').fill(password);
  await page.getByRole('button', { name: 'Connect GitHub account' }).click();
  await expect(page.getByRole('heading', { name: 'GitHub test identity provider' })).toBeVisible();
  await page.getByLabel('GitHub test account').selectOption('admin');
  await page.getByRole('button', { name: 'Approve GitHub sign-in' }).click();
  await expect(page).toHaveURL(baseURL + '/account');
  expect((await (await page.request.get('/api/v1/me')).json()).user.id).toBe(adminBefore.user.id);

  await page.goto('/admin/sso');
  await page.getByRole('combobox', { name: 'GitHub service' }).selectOption('enterprise');
  await page.getByLabel('Enterprise Server URL').fill('https://ghe.fixture.test');
  await expect(page.getByLabel('GitHub OAuth client secret')).toHaveAttribute('placeholder', 'Paste the client secret');
  await page.getByLabel('GitHub OAuth client secret').fill('fixture-client-secret-only');
  await page.getByRole('button', { name: 'Save GitHub configuration' }).click();
  await expect(page.getByRole('combobox', { name: 'GitHub service' })).toHaveValue('enterprise');
  await developer.goto('/login');
  await developer.getByRole('link', { name: 'Sign in with GitHub' }).click();
  expect(new URL(developer.url()).searchParams.get('authority')).toBe('ghe.fixture.test');
  await developer.getByRole('button', { name: 'Approve GitHub sign-in' }).click();
  const enterpriseUser = (await (await developer.request.get('/api/v1/me')).json()).user;
  expect(enterpriseUser).toMatchObject({ role: 'user', email: 'enterprise-github@sso.test' });
  expect(enterpriseUser.id).not.toBe(githubUser.id);
  expect(enterpriseUser.id).not.toBe(adminBefore.user.id);
  await developerContext.close();
});
