import { createRequire } from 'node:module';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { readFileSync, writeFileSync, existsSync } from 'node:fs';
const require = createRequire(new URL('../../web/package.json', import.meta.url));
const { firefox, expect } = require('@playwright/test');
const exec = promisify(execFile);
const root = process.env.S2D_A11Y_OUTPUT;
const readSpeech = () => existsSync(root + '/speech.jsonl') ? readFileSync(root + '/speech.jsonl', 'utf8').trim().split('\n').filter(Boolean).map(s => JSON.parse(s)) : [];
const results = [];
const browser = await firefox.launch({ headless: false, firefoxUserPrefs: { 'accessibility.force_disabled': -1 } });
let page;
try {
    const context = await browser.newContext({ baseURL: process.env.S2D_A11Y_URL });
    const api = async (path, data, method = 'POST') => {
        const r = await context.request.fetch('/api/v1' + path, { method, data });
        if (!r.ok()) {
            throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`);
        }
        return r.status() === 204 ? null : r.json();
    };
    await api('/setup', { displayName: 'Audit Admin', email: 'admin@audit.test', password: 'Isolated audit password 2026', setupToken: process.env.S2D_A11Y_SETUP_TOKEN });
    const { organization } = await api('/admin/organizations', { name: 'Accessibility Audit' });
    const { user } = await api('/admin/users', { displayName: 'Audit Member', email: 'member@audit.test', password: 'Isolated audit password 2026', role: 'user' });
    await api(`/admin/organizations/${organization.id}/members/${user.id}`, {}, 'PUT');
    const { team } = await api('/admin/teams', { name: 'Audit Team', organizationId: organization.id });
    const { project } = await api('/projects', { name: 'Keyboard Audit', organizationId: organization.id, description: 'Isolated accessibility fixture' });
    await api(`/projects/${project.id}/members/${user.id}`, { role: 'editor' }, 'PUT');
    await api(`/projects/${project.id}/teams/${team.id}`, { role: 'viewer' }, 'PUT');
    await api(`/projects/${project.id}/work-items`, { title: 'Audit keyboard issue', description: 'Initial description', status: 'backlog', priority: 'medium' });
    await api(`/projects/${project.id}/work-items`, { title: 'Another issue', status: 'ready', priority: 'low' });
    page = await context.newPage();
    const xdo = process.env.S2D_A11Y_XDOTOOL;
    const key = async (...keys) => {
        await exec(xdo, ['key', '--clearmodifiers', ...keys], { timeout: 10000 });
        await page.waitForTimeout(800);
    };
    const type = async (text) => {
        await exec(xdo, ['type', '--clearmodifiers', '--delay', '40', text], { timeout: 10000 });
        await page.waitForTimeout(800);
    };
    const save = () => writeFileSync(root + '/results.json', JSON.stringify({ browser: browser.version(), results }, null, 2));
    const speech = async (name, start, pattern) => {
        for (let i = 0; i < 40; i++) {
            const rows = readSpeech().slice(start);
            if (pattern.test(rows.map(r => r.text).join(' '))) {
                results.push({ name, utterances: rows });
                save();
                console.log('PASS', name, rows.map(r => r.text).join(' | '));
                return rows;
            }
            await page.waitForTimeout(200);
        }
        throw new Error(`${name}: expected ${pattern}, got ${readSpeech().slice(start).map(r => r.text).join(' | ')}`);
    };
    // Mantine's radio inputs are visually hidden but remain native keyboard targets.
    const focusByTab = async (locator, direction = 'Tab') => {
        await expect(locator).toBeAttached();
        for (let i = 0; i < 35; i++) {
            if (await locator.evaluate(e => e === document.activeElement)) return;
            await key(direction);
        }
        throw new Error('Could not Tab to ' + locator);
    };
    await page.goto(`/projects/${project.id}`);
    await expect(page.getByRole('heading', { name: 'Keyboard Audit', exact: true })).toBeVisible();
    const { stdout } = await exec(xdo, ['search', '--onlyvisible', '--class', 'firefox']);
    await exec(xdo, ['windowfocus', '--sync', stdout.trim().split('\n').at(-1)]);
    await page.waitForTimeout(5000);
    let start = readSpeech().length;
    await key('Control_L', 'Tab');
    await expect(page.getByRole('link', { name: 'Skip to main content' })).toBeFocused();
    await speech('skip link', start, /Skip to main content.*link/i);
    start = readSpeech().length;
    await key('Return');
    await expect(page.getByRole('main')).toBeFocused();
    await speech('skip enters main', start, /main content/i);
    // Keep Tab traversal in document order. Test browse-mode headings separately.
    start = readSpeech().length;
    await focusByTab(page.getByRole('textbox', { name: 'Search issues' }));
    await speech('search field label', start, /Search issues.*entry/i);
    start = readSpeech().length;
    await type('Audit keyboard');
    await expect(page.getByRole('status').filter({ hasText: 'Showing 1–1 of 1 issues' })).toBeVisible();
    await speech('filter result announcement', start, /Showing 1.*1 of 1 issues/i);
    start = readSpeech().length;
    await key('ctrl+a');
    await type('unmatched fixture');
    await expect(page.getByRole('heading', { name: 'No issues match these filters' })).toBeVisible();
    await speech('no matching result announcement', start, /Clear or adjust|No issues match|Showing 0/i);
    await key('ctrl+a', 'BackSpace');
    start = readSpeech().length;
    await focusByTab(page.getByRole('radio', { name: 'Board', exact: true }));
    await speech('planner view label', start, /Planner view.*Board.*radio button/i);
    // Orca enters browse mode on radio buttons; its standard command passes arrows to the control.
    await key('Insert+a');
    start = readSpeech().length;
    await key('Right');
    await expect(page.getByRole('columnheader', { name: 'Issue', exact: true })).toBeVisible();
    await speech('list view selection', start, /List.*radio button/i);
    await key('Left');
    await expect(page.getByRole('region', { name: /Backlog/ })).toBeVisible();
    await focusByTab(page.getByRole('button', { name: /Audit keyboard issue/ }));
    start = readSpeech().length;
    await key('Return');
    const dialog = page.getByRole('dialog', { name: 'Issue #1' });
    await expect(dialog.getByLabel('Title')).toBeFocused();
    await speech('issue title and initial field', start, /Issue #1.*dialog.*Title|Title.*entry/i);
    start = readSpeech().length;
    await key('Escape');
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('button', { name: /Audit keyboard issue/ })).toBeFocused();
    await speech('issue focus return', start, /Audit keyboard issue.*button/i);
    await key('Return');
    start = readSpeech().length;
    await key('Tab');
    await expect(dialog.getByLabel('Description', { exact: true })).toBeFocused();
    await speech('description label', start, /Description.*entry/i);
    await key('ctrl+a');
    await type('Edited with native keyboard and Orca.');
    start = readSpeech().length;
    await focusByTab(dialog.getByLabel('Add comment'));
    await speech('comment field label', start, /Add comment.*entry/i);
    await type('Screen reader discussion checked.');
    await key('Tab');
    start = readSpeech().length;
    await key('Return');
    await expect(dialog.getByText('Screen reader discussion checked.', { exact: true })).toBeVisible();
    await speech('comment confirmation', start, /Comment added|Screen reader discussion checked/i);
    await speech('notification dismiss button name', start, /Dismiss notification.*button/i);
    await focusByTab(dialog.getByRole('button', { name: 'Save issue' }));
    await key('Return');
    await expect(dialog).toBeHidden();
    // Return through the toolbar using native reverse Tab traversal.
    start = readSpeech().length;
    await focusByTab(page.getByRole('button', { name: 'Planning fields', exact: true }), 'shift+Tab');
    await key('Return');
    const fields = page.getByRole('dialog', { name: 'Planning fields' });
    await expect(fields).toBeVisible();
    await speech('planning dialog context', start, /Planning fields.*dialog/i);
    await expect(fields.getByRole('button', { name: 'Close dialog', exact: true })).toBeFocused();
    await speech('modal close button name', start, /Close dialog.*button/i);
    start = readSpeech().length;
    await focusByTab(fields.getByLabel('Label name'));
    await speech('label field', start, /Label name.*entry/i);
    await type('Audit label');
    await focusByTab(fields.getByRole('button', { name: 'Add label' }));
    start = readSpeech().length;
    await key('Return');
    await expect(fields.getByText('Audit label', { exact: true })).toBeVisible();
    await speech('label creation confirmation', start, /Label created/i);
    await focusByTab(fields.getByLabel('Label name'), 'shift+Tab');
    await type('Audit label');
    await focusByTab(fields.getByRole('button', { name: 'Add label' }));
    start = readSpeech().length;
    await key('Return');
    await expect(fields.getByRole('alert')).toBeVisible();
    await speech('validation error announcement', start, /already exists|unique|conflict/i);
    start = readSpeech().length;
    await key('Escape');
    await expect(fields).toBeHidden();
    await expect(page.getByRole('button', { name: 'Planning fields', exact: true })).toBeFocused();
    await speech('planning focus return', start, /Planning fields.*button/i);
    await focusByTab(page.getByRole('button', { name: 'Access', exact: true }));
    start = readSpeech().length;
    await key('Return');
    const access = page.getByRole('dialog', { name: 'Access · Keyboard Audit' });
    await expect(access).toBeVisible();
    await speech('access dialog title', start, /Access.*Keyboard Audit.*dialog/i);
    start = readSpeech().length;
    await focusByTab(access.getByLabel('Add team'));
    await speech('team access picker label', start, /Add team.*entry/i);
    start = readSpeech().length;
    await focusByTab(access.getByRole('button', { name: 'Remove Audit Team team access' }));
    await speech('team removal control name', start, /Remove Audit Team team access.*button/i);
    start = readSpeech().length;
    await focusByTab(access.getByRole('button', { name: 'Remove Audit Member access' }));
    await speech('member removal control name', start, /Remove Audit Member access.*button/i);
    start = readSpeech().length;
    await key('Escape');
    await expect(access).toBeHidden();
    await expect(page.getByRole('button', { name: 'Access', exact: true })).toBeFocused();
    await speech('access focus return', start, /Access.*button/i);
    // Use Orca's native structural-navigation keys in browse mode.
    await key('ctrl+Home');
    start = readSpeech().length;
    await key('h');
    await speech('heading navigation', start, /heading level/i);
    start = readSpeech().length;
    await key('h');
    await speech('project heading navigation', start, /Keyboard Audit.*heading level 1/i);
    start = readSpeech().length;
    await key('h');
    // Orca may split the visible label and visually hidden count into two utterances.
    await speech('board heading and count', start, /Backlog.*1 issue.*heading level 2/i);
    save();
    await page.screenshot({ path: root + '/audit.png' });
}
catch (error) {
    writeFileSync(root + '/results.json', JSON.stringify({ browser: browser.version(), results, error: String(error) }, null, 2));
    if (page)
        await page.screenshot({ path: root + '/failure.png' });
    throw error;
}
finally {
    await browser.close();
}
