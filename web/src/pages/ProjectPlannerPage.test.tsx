import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import type { Project, WorkItem } from '../types';
import { localDateKey } from '../dueDates';
import { ProjectPlannerPage } from './ProjectPlannerPage';

let userRole: 'admin' | 'user' = 'user';
vi.mock('../api', async (importOriginal) => ({ ...await importOriginal<typeof import('../api')>(), api: vi.fn() }));
vi.mock('../auth', () => ({ useAuth: () => ({ user: { role: userRole } }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('../components/management/ProjectMembersDialog', () => ({ ProjectMembersDialog: ({ project, onClose }: { project: { name: string } | null; onClose(): void }) => project ? <div>Access for {project.name}<button onClick={onClose}>Close access</button></div> : null }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return {
    ...actual,
    Select: ({ label, data, value, onChange, 'aria-label': ariaLabel }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void; 'aria-label'?: string }) => <label>{label}<select aria-label={ariaLabel ?? label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}><option key="empty" value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>,
    MultiSelect: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value: string[]; onChange(value: string[]): void }) => <label>{label}<select aria-label={label} multiple value={value} onChange={(event) => onChange(Array.from(event.currentTarget.selectedOptions).map((option) => option.value))}>{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>,
    SegmentedControl: ({ value, onChange }: { value: string; onChange(value: string): void }) => <select aria-label="View" value={value} onChange={(event) => onChange(event.currentTarget.value)}><option value="board">Board</option><option value="list">List</option></select>,
  };
});

const apiMock = vi.mocked(api);
const timestamp = '2026-01-02T12:00:00Z';
const memberUser = { id: 'user-1', displayName: 'Alex', email: 'alex@example.com', role: 'user' as const, disabled: false, createdAt: timestamp };
const project: Project = { id: 'project-1', organizationId: 'org-1', name: 'Control Plane', slug: 'control-plane', description: 'Core services', ownerId: memberUser.id, currentRole: 'owner', createdAt: timestamp };
const members = [{ user: memberUser, role: 'owner' as const, createdAt: timestamp }];
const items: WorkItem[] = [
  { id: 'item-1', projectId: project.id, number: 1, title: 'Build API', description: 'Implement endpoints', acceptanceNotes: '', labels: [], status: 'backlog' as const, priority: 'urgent' as const, assigneeId: memberUser.id, creatorId: memberUser.id, createdAt: timestamp, updatedAt: timestamp, version: 1 },
  { id: 'item-2', projectId: project.id, number: 2, title: 'Write docs', description: '', acceptanceNotes: '', labels: [], status: 'done' as const, priority: 'low' as const, creatorId: memberUser.id, createdAt: timestamp, updatedAt: timestamp, version: 1 },
];
const activity = [{ id: 'activity-1', workItemId: 'item-1', actor: memberUser, action: 'updated' as const, detail: 'Updated priority', createdAt: timestamp }];

function responses(path: string, projectValue = project, itemValues = items) {
  const clean = path.split("?")[0];
  if (clean === '/projects/project-1') return { project: projectValue };
  if (clean === '/projects/project-1/members') return { members };
  if (clean.startsWith('/projects/project-1/work-items/by-number/')) return { item: itemValues.find((item) => item.number === Number(clean.split('/').at(-1))) };
  if (clean === '/projects/project-1/work-items') {
    const params = new URLSearchParams(path.split('?')[1]);
    const query = params.get('q')?.toLowerCase() ?? '';
    const filtered = itemValues.filter((item) => (!query || (String(item.number) + ' ' + item.title + ' ' + item.description).toLowerCase().includes(query))
      && (!params.get('status') || item.status === params.get('status'))
      && (!params.get('priority') || item.priority === params.get('priority'))
      && (!params.get('assignee') || (params.get('assignee') === 'unassigned' ? !item.assigneeId : item.assigneeId === params.get('assignee')))
      && (!params.get('milestone') || (params.get('milestone') === 'none' ? !item.milestoneId : item.milestoneId === params.get('milestone')))
      && (!params.get('due') || (item.status !== 'done' && !!item.dueAt && (params.get('due') === 'overdue' ? item.dueAt.slice(0, 10) < (params.get('today') ?? '') : item.dueAt.slice(0, 10) >= (params.get('today') ?? '')))));
    const start = Number(params.get('cursor') ?? 0);
    return { items: filtered.slice(start, start + 50), page: { total: filtered.length, nextCursor: start + 50 < filtered.length ? String(start + 50) : '' } };
  }
  if (clean === '/projects/project-1/labels') return { labels: [] };
  if (clean === '/projects/project-1/milestones') return { milestones: [] };
  if (clean === '/projects/project-1/work-items/item-1/comments') return { comments: [] };
  if (path === '/projects/project-1/work-items/item-1/activity') return { activity };
  if (clean.endsWith('/comments')) return { comments: [] };
  if (clean.endsWith('/activity')) return { activity: [] };
  return undefined;
}
function Location() { return <span data-testid="location">{useLocation().pathname}</span>; }
function renderPlanner(path = '/projects/project-1') {
  // Paths may end in #comment-<ID>, as a comment's link does.
  return render(<MantineProvider><MemoryRouter initialEntries={[path]}><Location /><Routes><Route path="/projects/:projectID" element={<ProjectPlannerPage />} /><Route path="/projects/:projectID/issues/:issueNumber" element={<ProjectPlannerPage />} /><Route path="/projects" element={<span>Projects route</span>} /></Routes></MemoryRouter></MantineProvider>);
}

describe('ProjectPlannerPage', () => {
  beforeEach(() => { userRole = 'user'; apiMock.mockReset(); apiMock.mockImplementation(async (path) => responses(path) as never); });

  it('renders, filters, switches views, and opens an issue with activity', async () => {
    renderPlanner();
    expect(await screen.findByText('Build API')).toBeInTheDocument();
    expect(screen.getAllByText('Alex').length).toBeGreaterThan(0);
    fireEvent.click(screen.getByText('Build API').closest('button') as HTMLButtonElement);
    let issueDialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    fireEvent.click(issueDialog.querySelector('button') as HTMLButtonElement);
    fireEvent.change(screen.getByLabelText('Search issues'), { target: { value: 'missing' } });
    await waitFor(() => expect(screen.getByText('No issues match these filters')).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    fireEvent.change(screen.getByLabelText('Filter by status'), { target: { value: 'done' } });
    expect(await screen.findByText('Write docs')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Filter by priority'), { target: { value: 'low' } });
    fireEvent.change(screen.getByLabelText('Filter by assignee'), { target: { value: 'user-1' } });
    fireEvent.change(screen.getByLabelText('Filter by assignee'), { target: { value: 'unassigned' } });
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    fireEvent.change(screen.getByLabelText('View'), { target: { value: 'list' } });
    expect(await screen.findByRole('button', { name: '#1 · Build API' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '#1 · Build API' }));
    issueDialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    expect(issueDialog).toBeInTheDocument();
    expect(await screen.findByText(/updated priority/i)).toBeInTheDocument();
    expect(screen.getByTestId('location')).toHaveTextContent('/projects/project-1/issues/1');
  });

  it('opens an issue at the comment its link names', async () => {
    Element.prototype.scrollIntoView = vi.fn();
    const comment = { id: '7d1c2b9e-3f4a-4b5c-8d6e-0f1a2b3c4d5e', workItemId: 'item-1', author: memberUser, body: 'Linked comment', createdAt: timestamp };
    apiMock.mockImplementation(async (path) => (path.endsWith('/item-1/comments') ? { comments: [comment] } : responses(path)) as never);
    renderPlanner(`/projects/project-1/issues/1#comment-${comment.id}`);
    const linked = await screen.findByRole('article', { name: 'Comment by Alex' });
    expect(linked).toHaveAttribute('id', `comment-${comment.id}`);
    await waitFor(() => expect(linked).toHaveFocus());
  });

  it('creates and edits issues, project settings, and access', async () => {
    renderPlanner('/projects/project-1/issues/1');
    let dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    fireEvent.change(dialog.querySelector('input') as HTMLInputElement, { target: { value: 'Build stable API' } });
    fireEvent.change(dialog.querySelector('textarea') as HTMLTextAreaElement, { target: { value: 'Updated description' } });
    fireEvent.change(within(dialog).getByLabelText('Status'), { target: { value: 'in_progress' } });
    fireEvent.change(within(dialog).getByLabelText('Priority'), { target: { value: 'high' } });
    fireEvent.change(within(dialog).getByLabelText('Assignee'), { target: { value: '' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/work-items/item-1', expect.objectContaining({ method: 'PATCH' })));

    fireEvent.click(screen.getByRole('button', { name: 'New issue' }));
    dialog = await screen.findByRole('dialog', { name: 'New issue' });
    fireEvent.change(dialog.querySelector('input') as HTMLInputElement, { target: { value: 'Deploy service' } });
    const loadsBeforeCreate = apiMock.mock.calls.filter(([path, options]) => path === '/projects/project-1' && !options?.method).length;
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create issue' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/work-items', expect.objectContaining({ method: 'POST' })));
    await waitFor(() => expect(apiMock.mock.calls.filter(([path, options]) => path === '/projects/project-1' && !options?.method).length).toBeGreaterThan(loadsBeforeCreate));

    fireEvent.click(screen.getByRole('button', { name: 'Settings' }));
    dialog = await screen.findByRole('dialog', { name: 'Project settings' });
    fireEvent.change(dialog.querySelector('input') as HTMLInputElement, { target: { value: 'Control Plane 2' } });
    fireEvent.change(dialog.querySelector('textarea') as HTMLTextAreaElement, { target: { value: 'New project description' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save settings' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1', expect.objectContaining({ method: 'PATCH' })));
    fireEvent.click(screen.getByRole('button', { name: 'Planning fields' }));
    const planningDialog = await screen.findByRole('dialog', { name: 'Planning fields' });
    fireEvent.click(planningDialog.querySelector('button') as HTMLButtonElement);
    fireEvent.click(screen.getByRole('button', { name: 'Access' }));
    expect(screen.getByText('Access for Control Plane')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Close access'));
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }));
    dialog = await screen.findByRole('dialog', { name: 'Project settings' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete project' }));
    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/projects'));
  });

  it('finishes the new-issue save callback and reloads the board', async () => {
    renderPlanner();
    await screen.findByText('Build API');
    const loadsBefore = apiMock.mock.calls.filter(([path, options]) => path === '/projects/project-1' && !options?.method).length;
    fireEvent.click(screen.getByRole('button', { name: 'New issue' }));
    const dialog = await screen.findByRole('dialog', { name: 'New issue' });
    fireEvent.change(dialog.querySelector('input') as HTMLInputElement, { target: { value: 'Independent issue' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create issue' }));
    await waitFor(() => expect(apiMock.mock.calls.filter(([path, options]) => path === '/projects/project-1' && !options?.method).length).toBeGreaterThan(loadsBefore));
  });

  it('shows viewer, missing issue, empty planner, and load-error states', async () => {
    apiMock.mockImplementation(async (path) => responses(path, { ...project, description: '', currentRole: 'viewer' }) as never);
    const viewer = renderPlanner('/projects/project-1/issues/99');
    expect(await screen.findByText(/You have viewer access/)).toBeInTheDocument();
    expect(screen.getByText(/Issue #99 does not exist/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New issue' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Back to board' }));
    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/projects/project-1'));
    viewer.unmount();

    apiMock.mockImplementation(async (path) => responses(path, project, []) as never);
    renderPlanner();
    expect(await screen.findByText('Plan the first piece of work')).toBeInTheDocument();
    const newIssueButtons = screen.getAllByRole('button', { name: 'New issue' });
    newIssueButtons.forEach((button) => expect(button).toBeEnabled());
    fireEvent.click(newIssueButtons.at(-1)!);
    const emptyDialog = await screen.findByRole('dialog', { name: 'New issue' });
    fireEvent.click(emptyDialog.querySelector('button') as HTMLButtonElement);
  });

  it('reports planner, activity, issue, and settings failures', async () => {
    apiMock.mockRejectedValue(new Error('Planner offline'));
    const failed = renderPlanner();
    expect(await screen.findByText('Planner offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    failed.unmount();

    apiMock.mockReset();
    apiMock.mockImplementation(async (path, options) => {
      if (path.endsWith('/activity')) throw new Error('Activity offline');
      if (options?.method) throw new Error(path === '/projects/project-1' ? 'Settings denied' : 'Issue denied');
      return responses(path) as never;
    });
    renderPlanner('/projects/project-1/issues/1');
    let dialog = await screen.findByRole('dialog', { name: 'Issue #1' });
    expect(await within(dialog).findByText('Activity offline')).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Try again' }));
    fireEvent.change(within(dialog).getByLabelText('Priority'), { target: { value: 'low' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save issue' }));
    expect(await within(dialog).findByText('Issue denied')).toBeInTheDocument();
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }));
    dialog = await screen.findByRole('dialog', { name: 'Project settings' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save settings' }));
    expect(await within(dialog).findByText('Settings denied')).toBeInTheDocument();
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
  });

  it('browses later pages, searches the entire project, and resolves off-page links', async () => {
    const many = Array.from({ length: 101 }, (_, index) => {
      const number = 101 - index;
      return { ...items[0], id: 'deep-' + number, number, title: number === 1 ? 'Needle issue' : 'Fixture ' + number };
    });
    apiMock.mockImplementation(async (path) => responses(path, project, many) as never);
    const board = renderPlanner();
    expect(await screen.findByText('Showing 1–50 of 101 issues')).toBeInTheDocument();
    expect(screen.queryByText('Needle issue')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(await screen.findByText('Showing 51–100 of 101 issues')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(await screen.findByText('Showing 101–101 of 101 issues')).toBeInTheDocument();
    expect(screen.getByText('Needle issue')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Previous' }));
    expect(await screen.findByText('Showing 51–100 of 101 issues')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Search issues'), { target: { value: 'Needle' } });
    expect(await screen.findByText('Showing 1–1 of 1 issues')).toBeInTheDocument();
    const resultRegion = screen.getByRole('status');
    expect(resultRegion).toHaveAttribute('aria-atomic', 'true');
    fireEvent.change(screen.getByLabelText('Search issues'), { target: { value: 'No match' } });
    await waitFor(() => expect(resultRegion).toHaveTextContent('Showing 0 issues'));
    expect(screen.getByRole('status')).toBe(resultRegion);
    fireEvent.change(screen.getByLabelText('Search issues'), { target: { value: 'Needle' } });
    expect(await screen.findByText('Needle issue')).toBeInTheDocument();
    board.unmount();
    renderPlanner('/projects/project-1/issues/1');
    expect(await screen.findByRole('dialog', { name: 'Issue #1' })).toBeInTheDocument();
    expect(screen.getByText('Showing 1–50 of 101 issues')).toBeInTheDocument();
  }, 20_000);

  it('shows full-project milestone progress and triages due dates across views', async () => {
    const todayKey = localDateKey(new Date());
    const previous = new Date();
    previous.setDate(previous.getDate() - 1);
    const yesterdayKey = localDateKey(previous);
    const triageItems: WorkItem[] = [
      { ...items[0], id: 'late', title: 'Late work', milestoneId: 'milestone-1', dueAt: yesterdayKey + 'T12:00:00Z' },
      { ...items[0], id: 'today', title: 'Today work', milestoneId: 'milestone-1', dueAt: todayKey + 'T12:00:00Z' },
      { ...items[1], id: 'completed', title: 'Completed work', milestoneId: 'milestone-1', dueAt: yesterdayKey + 'T12:00:00Z' },
      { ...items[0], id: 'unplanned', title: 'Unplanned work' },
    ];
    apiMock.mockImplementation(async (path) => path === '/projects/project-1/milestones'
      ? { milestones: [{ id: 'milestone-1', projectId: project.id, title: 'Release', description: '', closed: false, openCount: 2, doneCount: 1, createdAt: timestamp }] } as never
      : path === '/projects/project-1/labels'
        ? { labels: [{ id: 'label-1', projectId: project.id, name: 'Backend', color: '#3366cc', createdAt: timestamp }] } as never
        : responses(path, project, triageItems) as never);
    renderPlanner();
    expect(await screen.findByText('Late work')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Release · 2 open · 1 done' })).toBeInTheDocument();
    expect(screen.getByText(/^Overdue /)).toBeInTheDocument();
    expect(screen.getByText('Due today')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Release · 2 open · 1 done' }));
    await waitFor(() => expect(screen.queryByText('Unplanned work')).not.toBeInTheDocument());
    expect(apiMock.mock.calls.some(([path]) => path.includes('milestone=milestone-1'))).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Release · 2 open · 1 done' }));
    expect(await screen.findByText('Unplanned work')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Filter by milestone'), { target: { value: 'none' } });
    await waitFor(() => expect(screen.queryByText('Late work')).not.toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    fireEvent.change(screen.getByLabelText('Filter by label'), { target: { value: 'label-1' } });
    await waitFor(() => expect(apiMock.mock.calls.some(([path]) => path.includes('label=label-1'))).toBe(true));
    fireEvent.change(screen.getByLabelText('Filter by label'), { target: { value: 'none' } });
    await waitFor(() => expect(apiMock.mock.calls.some(([path]) => path.includes('label=none'))).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    await waitFor(() => expect(screen.getByLabelText('Filter by label')).toHaveValue(''));
    fireEvent.change(screen.getByLabelText('Filter by due date'), { target: { value: 'overdue' } });
    expect(await screen.findByText('Showing 1–1 of 1 issues')).toBeInTheDocument();
    expect(screen.getByText('Late work')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Filter by due date'), { target: { value: 'upcoming' } });
    expect(await screen.findByText('Today work')).toBeInTheDocument();
    expect(screen.queryByText('Completed work')).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('View'), { target: { value: 'list' } });
    expect(screen.getByRole('columnheader', { name: 'Due' })).toBeInTheDocument();
    expect(screen.getByText('Due today')).toBeInTheDocument();
  });
});
