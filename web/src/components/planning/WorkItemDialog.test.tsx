import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import type { ProjectLabel, ProjectMilestone, WorkItemComment } from '../../extendedTypes';
import type { ProjectMember, WorkItem, WorkItemActivity } from '../../types';
import { WorkItemDialog } from './WorkItemDialog';

vi.mock('../../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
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
const item: WorkItem = { id: 'item-1', projectId: 'project-1', number: 1, title: 'Build API', description: 'Endpoints', acceptanceNotes: 'All tests pass', status: 'backlog', priority: 'high', assigneeId: user.id, milestoneId: milestone.id, dueAt: timestamp, labels: [label], creatorId: user.id, createdAt: timestamp, updatedAt: timestamp };
const activity: WorkItemActivity[] = [{ id: 'activity-1', workItemId: item.id, actor: user, action: 'updated', detail: 'Updated priority', createdAt: timestamp }];
const comment: WorkItemComment = { id: 'comment-1', workItemId: item.id, author: user, body: 'Looks good', createdAt: timestamp };

function renderDialog() {
  return render(<MantineProvider><WorkItemDialog opened projectID="project-1" members={members} labels={[label]} milestones={[milestone]} currentUserID={user.id} isAdmin={false} item={item} canEdit onClose={vi.fn()} onSaved={vi.fn(async () => {})} /></MantineProvider>);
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
});
