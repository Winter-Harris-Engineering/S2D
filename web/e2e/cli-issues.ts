import { expect } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

type Issue = { id: string; number: number; title: string; description: string; acceptanceNotes: string; status: string; priority: string; version: number; assigneeId?: string; assignee?: { email: string }; milestone?: { title: string } };

// Issue text from files and standard input, every issues list filter, and
// partial and conditional updates, through the built CLI against a real server.
export function verifyCLIIssueTextFiltersAndVersions(cli: string, env: NodeJS.ProcessEnv, organization: string, email: string) {
  const exec = (args: string[], input?: string) => spawnSync(cli, args, { env, encoding: 'utf8', input: input ?? '' });
  function run(args: string[], input?: string) {
    const result = exec([...args, '--json'], input);
    expect(result.status, args.join(' ') + '\n' + result.stderr).toBe(0);
    expect(result.stderr).toBe('');
    return JSON.parse(result.stdout);
  }
  function fail(args: string[], input?: string) {
    const result = exec([...args, '--json'], input);
    expect(result.status, args.join(' ') + '\n' + result.stdout).toBe(1);
    expect(result.stdout).toBe('');
    return JSON.parse(result.stderr) as { error: string; status?: number };
  }
  const directory = join(dirname(env.S2D_CONFIG!), 'issue-text');
  mkdirSync(directory, { recursive: true });
  const file = (name: string, content: string | Buffer) => {
    const path = join(directory, name);
    writeFileSync(path, content, { mode: 0o600 });
    return path;
  };

  const { project } = run(['projects', 'create', '--organization', organization, '--name', 'CLI issue text and filters', '--description-file', file('project.md', 'Created from a file\n')]);
  expect(project.description).toBe('Created from a file');
  const scope = ['--project', project.id];
  const show = (number: number) => run(['issues', 'show', ...scope, '--number', String(number)]).item as Issue;
  const numbers = (...filters: string[]) => (run(['issues', 'list', ...scope, ...filters]) as Issue[]).map((issue) => issue.number).sort((a, b) => a - b);

  // Shell-hostile text arrives unchanged from files and standard input.
  const special = 'Run `make test` with $HOME and ${PATH}; "double" and \'single\' quotes; C:\\Users\\path\\ and a literal \\n; café, naïve, 日本語, ✓\n';
  const description = special + 'A line of design notes for a nine-kilobyte description.\n'.repeat(160);
  const acceptance = special + '- An acceptance check read from a file.\n'.repeat(225);
  expect(Buffer.byteLength(description)).toBeGreaterThan(9000);
  expect(Buffer.byteLength(acceptance)).toBeGreaterThan(9000);
  const { item: fromFiles } = run(['issues', 'create', ...scope, '--title', 'Text from files', '--description-file', file('description.md', description), '--acceptance-notes-file', file('acceptance.md', acceptance)]);
  expect(fromFiles.version).toBe(1);
  expect(show(fromFiles.number)).toMatchObject({ description: description.trim(), acceptanceNotes: acceptance.trim() });

  const windowsText = file('windows.md', '\uFEFF' + special.split('\n').join('\r\n') + 'Second line\r\n');
  const stdin = run(['issues', 'update', ...scope, '--number', String(fromFiles.number), '--description-file', windowsText, '--acceptance-notes-file', '-'], 'Accepted from standard input\r\n').item as Issue;
  expect(stdin).toMatchObject({ description: special + 'Second line', acceptanceNotes: 'Accepted from standard input', title: 'Text from files', version: 2 });
  const { item: fromStdin } = run(['issues', 'create', ...scope, '--title', 'Text from standard input', '--description-file', '-'], special);
  expect(show(fromStdin.number).description).toBe(special.trim());
  expect(run(['issues', 'comment', ...scope, '--number', String(fromStdin.number), '--body-file', '-'], 'Evidence from standard input').comment.body).toBe('Evidence from standard input');
  const { item: fromJSON } = run(['api', 'post', `projects/${project.id}/work-items`, '--data-file', file('issue.json', JSON.stringify({ title: 'Text from a JSON file', description: special }))]);
  expect(show(fromJSON.number).description).toBe(special.trim());

  // A bad file fails before any request.
  const before = numbers().length;
  const create = ['issues', 'create', ...scope, '--title', 'Must not exist'];
  for (const [args, message, input] of [
    [[...create, '--description-file', file('long.md', 'x'.repeat(10412))], '--description-file is 10,412 bytes; the limit is 10,000'],
    [[...create, '--description-file', file('utf16.md', Buffer.from('\uFEFFUTF-16 text', 'utf16le'))], '--description-file is UTF-16 text; save it as UTF-8'],
    [[...create, '--acceptance-notes-file', file('nul.md', Buffer.from('a\u0000b'))], '--acceptance-notes-file contains a NUL byte'],
    [[...create, '--description-file', file('latin1.md', Buffer.from([0x63, 0x61, 0x66, 0xe9]))], '--description-file is not UTF-8 text'],
    [[...create, '--description-file', file('empty.md', '')], '--description-file is empty'],
    [[...create, '--description-file', join(directory, 'missing.md')], '--description-file: open'],
    [[...create, '--description', 'inline', '--description-file', file('both.md', 'file')], '--description and --description-file cannot be used together'],
    [[...create, '--description-file', '-', '--acceptance-notes-file', '-'], 'both read standard input', 'text'],
    [['api', 'post', `projects/${project.id}/work-items`, '--data-file', file('bad.json', '{"title":')], '--data-file must be valid JSON'],
  ] as Array<[string[], string, string?]>) {
    expect(fail(args, input).error).toContain(message);
  }
  expect(numbers()).toHaveLength(before);

  // Limits count bytes of UTF-8: multibyte text exactly at a limit is accepted,
  // and one byte more fails with the server's message giving the limit in bytes.
  const bytes = (count: number) => {
    const text = 'x' + 'é€😀'.repeat(Math.floor((count - 1) / 9));
    return text + 'y'.repeat(count - Buffer.byteLength(text));
  };
  const atLimit = run(['issues', 'create', ...scope, '--title', bytes(200), '--description-file', file('at-limit.md', bytes(10000)), '--acceptance-notes', bytes(10000)]).item as Issue;
  expect(Buffer.byteLength(atLimit.title)).toBe(200);
  expect(Buffer.byteLength(show(atLimit.number).description)).toBe(10000);
  expect(run(['issues', 'comment', ...scope, '--number', String(atLimit.number), '--body', bytes(5000)]).comment.body).toBe(bytes(5000));
  for (const [args, message] of [
    [['issues', 'create', ...scope, '--title', bytes(201)], 'title must not exceed 200 bytes'],
    [[...create, '--acceptance-notes', bytes(10001)], 'acceptanceNotes must not exceed 10000 bytes'],
    [['issues', 'update', ...scope, '--number', String(atLimit.number), '--description', bytes(10001)], 'description must not exceed 10000 bytes'],
    [['issues', 'comment', ...scope, '--number', String(atLimit.number), '--body', bytes(5001)], 'body must not exceed 5000 bytes'],
    [['milestones', 'create', ...scope, '--title', 'Limits', '--description', bytes(2001)], 'description must not exceed 2000 bytes'],
  ] as Array<[string[], string]>) {
    expect(fail(args)).toEqual({ error: message, status: 400 });
  }

  // Every filter applies to the whole project, alone and combined.
  const { label } = run(['labels', 'create', ...scope, '--name', 'Backend', '--color', '#3366cc']);
  run(['milestones', 'create', ...scope, '--title', 'Filter milestone']);
  const day = 24 * 60 * 60 * 1000;
  const past = new Date(Date.now() - 2 * day).toISOString().slice(0, 10);
  const future = new Date(Date.now() + 2 * day).toISOString().slice(0, 10);
  const planned = run(['issues', 'create', ...scope, '--title', 'Filtered work', '--labels', 'Backend', '--milestone', 'Filter milestone', '--priority', 'high', '--assignee', 'me', '--due', past, '--status', 'ready']).item as Issue;
  expect(planned).toMatchObject({ milestone: { title: 'Filter milestone' }, assignee: { email } });
  const later = run(['issues', 'create', ...scope, '--title', 'Later work', '--priority', 'low', '--due', future]).item as Issue;
  const everyone = numbers();
  const others = everyone.filter((number) => number !== planned.number);
  expect(numbers('--label', 'backend')).toEqual([planned.number]);
  expect(numbers('--label', label.id)).toEqual([planned.number]);
  expect(numbers('--label', 'none')).toEqual(others);
  expect(numbers('--milestone', 'Filter milestone')).toEqual([planned.number]);
  expect(numbers('--milestone', 'none')).toEqual(others);
  expect(numbers('--priority', 'high')).toEqual([planned.number]);
  expect(numbers('--priority', 'low')).toEqual([later.number]);
  expect(numbers('--assignee', 'me')).toEqual([planned.number]);
  expect(numbers('--assignee', email)).toEqual([planned.number]);
  expect(numbers('--assignee', 'unassigned')).toEqual(others);
  expect(numbers('--due', 'overdue')).toEqual([planned.number]);
  expect(numbers('--due', 'upcoming')).toEqual([later.number]);
  expect(numbers('--label', 'Backend', '--milestone', 'Filter milestone', '--assignee', 'me', '--priority', 'high', '--due', 'overdue', '--status', 'ready', '--query', 'Filtered')).toEqual([planned.number]);
  expect(numbers('--label', 'Backend', '--status', 'backlog')).toEqual([]);
  expect(exec(['issues', 'list', ...scope, '--label', 'Backend', '--status', 'done']).stdout).toContain('No issues in CLI issue text and filters match these filters');
  expect(fail(['issues', 'list', ...scope, '--label', 'Missing'])).toEqual({ error: 'label "Missing" was not found' });
  expect(fail(['issues', 'list', ...scope, '--milestone', 'Missing'])).toEqual({ error: 'milestone "Missing" was not found' });
  expect(fail(['issues', 'list', ...scope, '--assignee', 'nobody@example.com'])).toEqual({ error: 'assignee "nobody@example.com" is not an active project member' });
  const unknownParameter = fail(['api', 'get', `projects/${project.id}/work-items?labels=${label.id}`]);
  expect(unknownParameter).toMatchObject({ status: 400, error: expect.stringContaining('unknown query parameter "labels"') });

  // --fields keeps only the named fields, and --limit stops early, highest number first.
  expect(run(['issues', 'list', ...scope, '--fields', 'number,Title,milestone', '--limit', '2'])).toEqual([
    { number: later.number, title: 'Later work' },
    { number: planned.number, title: 'Filtered work', milestone: expect.objectContaining({ title: 'Filter milestone' }) },
  ]);
  expect(exec(['issues', 'list', ...scope, '--limit', '1']).stdout).toBe(`#${later.number}\tbacklog\tlow\tunassigned\tLater work\n`);
  expect(fail(['issues', 'list', ...scope, '--fields', 'number,size']).error).toContain('--fields names unknown issue field "size"; use id, projectId, number');

  // Updates send only the fields given; --if-version refuses a stale rewrite.
  run(['api', 'patch', `projects/${project.id}/work-items/${planned.id}`, '--data', '{"status":"done"}']);
  const partial = run(['issues', 'update', ...scope, '--number', String(planned.number), '--priority', 'urgent']).item as Issue;
  expect(partial).toMatchObject({ status: 'done', priority: 'urgent', title: 'Filtered work', version: 3, milestone: { title: 'Filter milestone' } });
  const stale = fail(['issues', 'update', ...scope, '--number', String(planned.number), '--description', 'Stale rewrite', '--if-version', '1']);
  expect(stale.status).toBe(409);
  expect(stale.error).toContain(`issue #${planned.number} is at version 3, not 1`);
  const human = exec(['issues', 'update', ...scope, '--number', String(planned.number), '--description', 'Stale rewrite', '--if-version', '2']);
  expect(human.status).toBe(1);
  expect(human.stderr).toContain('is at version 3, not 2');
  expect(show(planned.number)).toMatchObject({ description: '', version: 3 });
  const current = run(['issues', 'update', ...scope, '--number', String(planned.number), '--description-file', file('rewrite.md', 'Rewritten at version 3'), '--if-version', '3']).item as Issue;
  expect(current).toMatchObject({ description: 'Rewritten at version 3', status: 'done', priority: 'urgent', version: 4 });

  expect(run(['api', 'delete', `projects/${project.id}`])).toBeNull();
}
