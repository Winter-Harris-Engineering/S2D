import { MantineProvider } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '../../api';
import type { ProjectLabel, ProjectMilestone, WorkItemComment } from '../../extendedTypes';
import type { ProjectMember, WorkItem, WorkItemActivity } from '../../types';
import { WorkItemDialog } from './WorkItemDialog';

vi.mock('../../api', async (importOriginal) => ({ ...await importOriginal<typeof import('../../api')>(), api: vi.fn() }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  const Select = ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange(event.currentTarget.value || null)}><option value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>;
  const MultiSelect = ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value: string[]; onChange(value: string[]): void }) => <label>{label}<select aria-label={label} multiple value={value} onChange={(event) => onChange(Array.from(event.currentTarget.selectedOptions).map((option) => option.value))}>{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>;
  return { ...actual, Select, MultiSelect };
});

const apiMock = vi.mocked(api);
const timestamp = '2026-01-02T12:00:00Z';
const user = { id: 'user-1', displayName: 'Alex', email: 'alex@example.com', role: 'user' as const, disabled: false, createdAt: timestamp };
const members: ProjectMember[] = [{ user, role: 'owner', createdAt: timestamp }];
const label: ProjectLabel = { id: 'label-1', projectId: 'project-1', name: 'backend', color: '#7950f2', createdAt: timestamp };
const milestone: ProjectMilestone = { id: 'milestone-1', projectId: 'project-1', title: 'Beta', description: '', closed: false, openCount: 1, doneCount: 0, createdAt: timestamp };
const item: WorkItem = { id: 'item-1', projectId: 'project-1', number: 1, title: 'Build API', description: 'Endpoints', acceptanceNotes: 'All tests pass', status: 'backlog', priority: 'high', assigneeId: user.id, milestoneId: milestone.id, dueAt: timestamp, labels: [label], creatorId: user.id, createdAt: timestamp, updatedAt: timestamp, version: 1 };
const activity: WorkItemActivity[] = [{ id: 'activity-1', workItemId: item.id, actor: user, action: 'updated', detail: 'Updated priority', createdAt: timestamp }];
const comment: WorkItemComment = { id: 'comment-1', workItemId: item.id, author: user, body: 'Looks good', createdAt: timestamp };

function renderDialog(onSaved = vi.fn(async () => {}), shown: WorkItem | null = item, focusCommentID?: string) {
  return render(<MantineProvider><WorkItemDialog opened projectID="project-1" members={members} labels={[label]} milestones={[milestone]} currentUserID={user.id} isAdmin={false} item={shown ?? undefined} canEdit focusCommentID={focusCommentID} onClose={vi.fn()} onSaved={onSaved} /></MantineProvider>);
}

// patches lists the bodies of the PATCH requests sent so far.
function patches() {
  return apiMock.mock.calls.filter(([, options]) => options?.method === 'PATCH').map(([, options]) => JSON.parse(String(options!.body)));
}

function conflict(current: WorkItem) {
  return new ApiError('issue #1 is at version 2, not 1', 409, { status: 409, item: current });
}

describe('WorkItemDialog', () => {
  beforeEach(() => {
    apiMock.mockReset();
    apiMock.mockImplementation(async (path) => path.endsWith('/activity') ? { activity } as never : path.endsWith('/comments') ? { comments: [comment] } as never : undefined as never);
  });

  it('edits every planning field and manages discussion comments', async () => {
    renderDialog();
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    expect(await within(dialog).findByText('Looks good')).toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText('Acceptance notes'), { target: { value: 'Verified in staging' } });
    fireEvent.change(within(dialog).getByLabelText('Due date'), { target: { value: '2026-11-01' } });
    fireEvent.change(within(dialog).getByLabelText('Milestone'), { target: { value: '' } });
    fireEvent.change(within(dialog).getByLabelText('Labels'));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/work-items/item-1', expect.objectContaining({ method: 'PATCH', body: expect.stringContaining('Verified in staging') })));

    fireEvent.change(within(dialog).getByLabelText('Add comment'), { target: { value: 'Ready to merge' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Comment' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/work-items/item-1/comments', expect.objectContaining({ method: 'POST' })));
    fireEvent.click(within(dialog).getByLabelText('Delete comment by Alex'));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/work-items/item-1/comments/comment-1', { method: 'DELETE' }));
  });

  it('reports comment creation and deletion failures', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method === 'POST') throw new Error('Comment denied');
      if (options?.method === 'DELETE') throw new Error('Delete denied');
      return path.endsWith('/activity') ? { activity } as never : { comments: [comment] } as never;
    });
    renderDialog();
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    await within(dialog).findByText('Looks good');
    fireEvent.change(within(dialog).getByLabelText('Add comment'), { target: { value: 'Blocked' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Comment' }));
    expect(await within(dialog).findByText('Comment denied')).toBeInTheDocument();
    fireEvent.click(within(dialog).getByLabelText('Delete comment by Alex'));
    expect(await within(dialog).findByText('Delete denied')).toBeInTheDocument();
  });

  it('sends only the changed fields with the version it read', async () => {
    const onSaved = vi.fn(async () => {});
    renderDialog(onSaved);
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    expect(patches()).toEqual([]);
    fireEvent.change(within(dialog).getByLabelText('Description'), { target: { value: 'Endpoints and docs' } });
    fireEvent.change(within(dialog).getByLabelText('Due date'), { target: { value: '' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(2));
    expect(patches()).toEqual([{ description: 'Endpoints and docs', dueAt: '', ifVersion: 1 }]);
  });

  it('saves again on top of changes to other fields', async () => {
    const onSaved = vi.fn(async () => {});
    // Someone else changed the status and, to the same value, the description.
    const current: WorkItem = { ...item, status: 'done', description: 'Endpoints and docs', version: 2 };
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method === 'PATCH' && patches().length === 1) throw conflict(current);
      return path.endsWith('/activity') ? { activity } as never : path.endsWith('/comments') ? { comments: [] } as never : undefined as never;
    });
    renderDialog(onSaved);
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    fireEvent.change(within(dialog).getByLabelText(/^Title/), { target: { value: 'Build the API' } });
    fireEvent.change(within(dialog).getByLabelText('Description'), { target: { value: 'Endpoints and docs' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    expect(patches()).toEqual([
      { title: 'Build the API', description: 'Endpoints and docs', ifVersion: 1 },
      { title: 'Build the API', description: 'Endpoints and docs', ifVersion: 2 },
    ]);
  });

  it('keeps the draft when someone changed the same fields, then overwrites or discards', async () => {
    const onSaved = vi.fn(async () => {});
    const current: WorkItem = { ...item, title: 'Their title', description: 'Their description', labels: [], version: 2 };
    let conflicts = 2;
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method === 'PATCH' && conflicts > 0) {
        conflicts -= 1;
        throw conflict(current);
      }
      return path.endsWith('/activity') ? { activity } as never : path.endsWith('/comments') ? { comments: [] } as never : undefined as never;
    });
    renderDialog(onSaved);
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    fireEvent.change(within(dialog).getByLabelText(/^Title/), { target: { value: 'My title' } });
    fireEvent.change(within(dialog).getByLabelText('Description'), { target: { value: 'My description' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    expect(await within(dialog).findByText('Title and Description changed since you opened it. Your draft is kept.')).toBeInTheDocument();
    expect(within(dialog).getByLabelText('Description')).toHaveValue('My description');
    expect(within(dialog).getByRole('button', { name: 'Save issue' })).toBeDisabled();

    // Overwrite keeps their label change: only the fields this person changed are sent.
    fireEvent.click(within(dialog).getByRole('button', { name: 'Overwrite with my changes' }));
    await waitFor(() => expect(patches()).toHaveLength(2));
    expect(patches()[1]).toEqual({ title: 'My title', description: 'My description', ifVersion: 2 });
    expect(await within(dialog).findByText(/changed since you opened it/)).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole('button', { name: 'Discard my changes' }));
    expect(within(dialog).queryByText(/changed since you opened it/)).not.toBeInTheDocument();
    expect(within(dialog).getByLabelText('Description')).toHaveValue('Their description');
    fireEvent.change(within(dialog).getByLabelText('Acceptance notes'), { target: { value: 'Reviewed' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    expect(patches()[2]).toEqual({ acceptanceNotes: 'Reviewed', ifVersion: 2 });
  });

  it('names a single conflicting field and reports other failures', async () => {
    const current: WorkItem = { ...item, priority: 'low', version: 2 };
    const failures: unknown[] = [conflict(current), new ApiError('priority must be low, medium, high, or urgent', 400), 'unexpected'];
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method === 'PATCH') throw failures.shift();
      return path.endsWith('/activity') ? { activity } as never : path.endsWith('/comments') ? { comments: [] } as never : undefined as never;
    });
    renderDialog();
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    fireEvent.change(within(dialog).getByLabelText('Priority'), { target: { value: 'urgent' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    expect(await within(dialog).findByText('Priority changed since you opened it. Your draft is kept.')).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Overwrite with my changes' }));
    expect(await within(dialog).findByText('priority must be low, medium, high, or urgent')).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    expect(await within(dialog).findByText('Unable to save issue')).toBeInTheDocument();
  });

  it('creates an issue with every field', async () => {
    const onSaved = vi.fn(async () => {});
    renderDialog(onSaved, null);
    const dialog = await screen.findByRole('dialog', { name: 'New issue' });
    expect(within(dialog).queryByRole('button', { name: 'Copy link' })).not.toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText(/^Title/), { target: { value: 'Plan release' } });
    fireEvent.change(within(dialog).getByLabelText('Due date'), { target: { value: '2026-11-01' } });
    fireEvent.change(within(dialog).getByLabelText('Assignee'), { target: { value: user.id } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create issue' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    const [, options] = apiMock.mock.calls.find(([, request]) => request?.method === 'POST')!;
    expect(JSON.parse(String(options!.body))).toEqual({ title: 'Plan release', description: '', acceptanceNotes: '', status: 'backlog', priority: 'medium', assigneeId: user.id, milestoneId: '', labelIds: [], dueAt: '2026-11-01T12:00:00.000Z' });
  });

  it('copies the issue link, and builds it for servers that send none', async () => {
    const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('Clipboard blocked'));
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    const link = 'https://s2d.example.com/projects/project-1/issues/1';
    const view = renderDialog(undefined, { ...item, url: link });
    fireEvent.click(within(await screen.findByRole('dialog', { name: 'Issue #1' })).getByRole('button', { name: 'Copy link' }));
    await waitFor(() => expect(notifications.show).toHaveBeenCalledWith({ color: 'teal', message: 'Copied the link to issue #1' }));
    expect(writeText).toHaveBeenCalledWith(link);
    view.unmount();

    renderDialog();
    fireEvent.click(within(await screen.findByRole('dialog', { name: 'Issue #1' })).getByRole('button', { name: 'Copy link' }));
    const built = `${window.location.origin}/projects/project-1/issues/1`;
    await waitFor(() => expect(notifications.show).toHaveBeenCalledWith({ color: 'red', message: `Unable to copy the link. Copy it from the address bar: ${built}` }));
    expect(writeText).toHaveBeenLastCalledWith(built);
  });

  it('opens at a linked comment and focuses it once', async () => {
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    renderDialog(undefined, item, 'comment-1');
    const linked = await screen.findByRole('article', { name: 'Comment by Alex' });
    expect(linked).toHaveAttribute('id', 'comment-comment-1');
    expect(linked).toHaveAttribute('data-linked', 'true');
    await waitFor(() => expect(linked).toHaveFocus());
    expect(scrollIntoView).toHaveBeenCalledWith({ block: 'center' });

    // A new comment reloads the discussion without taking focus back.
    const dialog = screen.getByRole('dialog', { name: 'Issue #1' });
    const box = within(dialog).getByLabelText('Add comment');
    box.focus();
    fireEvent.change(box, { target: { value: 'Thanks' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Comment' }));
    await waitFor(() => expect(notifications.show).toHaveBeenCalledWith({ color: 'teal', message: 'Comment added' }));
    expect(box).toHaveFocus();
    expect(scrollIntoView).toHaveBeenCalledTimes(1);
  });

  it('stays on the first field when the linked comment is gone', async () => {
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    renderDialog(undefined, item, 'deleted-comment');
    const dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    await within(dialog).findByText('Looks good');
    await waitFor(() => expect(within(dialog).getByLabelText(/^Title/)).toHaveFocus());
    expect(scrollIntoView).not.toHaveBeenCalled();
  });
});
