import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { OrganizationMembershipPage, OrganizationOverviewPage, OrganizationProjectsPage, OrganizationsPage } from './OrganizationsPage';

let role: 'admin' | 'user' = 'admin';
vi.mock('../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('../auth', () => ({ useAuth: () => ({ user: { role } }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('../components/management/MembershipDialogs', () => ({ TeamMembersDialog: ({ team, onClose }: { team: { name: string } | null; onClose(): void }) => team ? <div>Managing team {team.name}<button onClick={onClose}>Close team manager</button></div> : null }));
vi.mock('../components/management/ProjectMembersDialog', () => ({ ProjectMembersDialog: ({ project, onClose }: { project: { name: string } | null; onClose(): void }) => project ? <div>Managing project {project.name}<button onClick={onClose}>Close project access</button></div> : null }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return { ...actual, Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}><option key="empty" value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label> };
});

const apiMock = vi.mocked(api);
const createdAt = '2026-01-01T00:00:00Z';
const organization = { id: 'org-1', name: 'Engineering', slug: 'engineering', createdAt };
const owner = { id: 'user-1', displayName: 'Owner', email: 'owner@example.com', role: 'user' as const, disabled: false, createdAt };
const candidate = { ...owner, id: 'user-2', displayName: 'Candidate', email: 'candidate@example.com' };
const team = { id: 'team-1', organizationId: 'org-1', name: 'Platform', slug: 'platform', createdAt };
const project = { id: 'project-1', organizationId: 'org-1', name: 'Control Plane', slug: 'control-plane', description: 'Core services', ownerId: owner.id, currentRole: 'owner' as const, createdAt };
const memberships = [
  { user: owner, direct: true, teams: [] },
  { user: candidate, direct: false, teams: [team] },
];

function workspaceResponse(path: string) {
  if (path === '/organizations/org-1') return { organization };
  if (path === '/organizations/org-1/memberships') return { memberships };
  if (path === '/organizations/org-1/teams') return { teams: [team] };
  if (path === '/organizations/org-1/projects') return { projects: [project] };
  if (path === '/admin/users') return { users: [owner, candidate] };
  if (path === '/organizations') return { organizations: [organization] };
  return undefined;
}

function renderRoute(element: React.ReactNode, path = '/organizations/org-1') {
  return render(<MantineProvider><MemoryRouter initialEntries={[path]}><Routes><Route path="/organizations/:organizationID/*" element={element} /><Route path="/organizations" element={element} /></Routes></MemoryRouter></MantineProvider>);
}
async function openDialog(name: string) { return screen.findByRole('dialog', { name }); }

describe('organization pages', () => {
  beforeEach(() => { role = 'admin'; apiMock.mockReset(); apiMock.mockImplementation(async (path) => workspaceResponse(path) as never); });

  it('lists and creates organizations, including empty, user, and failure states', async () => {
    const page = renderRoute(<OrganizationsPage />, '/organizations');
    expect(await screen.findByText('Engineering')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'New organization' }));
    let dialog = await openDialog('Create organization');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Research' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create organization' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations', expect.objectContaining({ method: 'POST' })));
    page.unmount();

    role = 'user';
    apiMock.mockResolvedValue({ organizations: [] } as never);
    const empty = renderRoute(<OrganizationsPage />, '/organizations');
    expect(await screen.findByText('No organizations available')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New organization' })).not.toBeInTheDocument();
    empty.unmount();

    role = 'admin';
    apiMock.mockRejectedValue(new Error('Organizations offline'));
    renderRoute(<OrganizationsPage />, '/organizations');
    expect(await screen.findByText('Organizations offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(1));
  });

  it('shows the organization dashboard and edits its name', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    renderRoute(<OrganizationOverviewPage />);
    expect(await screen.findByText('Members', { exact: true })).toBeInTheDocument();
    expect(screen.getByText('Control Plane')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Edit organization' }));
    const dialog = await openDialog('Edit organization');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Engineering Group' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save organization' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1', expect.objectContaining({ method: 'PATCH' })));
    fireEvent.click(screen.getByRole('button', { name: 'Delete organization' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1', { method: 'DELETE' }));
  });

  it('manages direct and team-derived organization membership', async () => {
    renderRoute(<OrganizationMembershipPage />);
    expect(await screen.findByText('Team · Platform')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Add direct organization member'), { target: { value: 'user-2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add member' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1/members/user-2', { method: 'PUT' }));
    fireEvent.click(screen.getByLabelText('Remove Owner from organization'));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1/members/user-1', { method: 'DELETE' }));
    fireEvent.click(screen.getByRole('button', { name: 'New team' }));
    const dialog = await openDialog('Create team');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Quality' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create team' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/teams', expect.objectContaining({ method: 'POST' })));
    fireEvent.click(screen.getByLabelText('Manage Platform members'));
    expect(screen.getByText('Managing team Platform')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Close team manager'));
  });

  it('creates, edits, and manages projects within an organization', async () => {
    renderRoute(<OrganizationProjectsPage />);
    expect(await screen.findByText('Control Plane')).toBeInTheDocument();
    // As on the Projects page, the card's one link covers it; Edit and Manage access sit above.
    const link = screen.getByRole('link', { name: 'Open board for Control Plane' });
    expect(link).toHaveAttribute('href', '/projects/project-1');
    expect(link).toHaveClass('project-card-link');
    const card = link.closest('.project-card') as HTMLElement;
    expect(within(card).getAllByRole('link')).toHaveLength(1);
    expect(within(card).getByRole('button', { name: 'Edit Control Plane' })).toHaveClass('project-card-action');
    expect(within(card).getByRole('button', { name: 'Manage Control Plane access' })).toHaveClass('project-card-action');
    fireEvent.click(screen.getByRole('button', { name: 'New project' }));
    let dialog = await openDialog('Create project');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Release Train' } });
    fireEvent.change(within(dialog).getByLabelText('Description'), { target: { value: 'Ship it' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create project' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects', expect.objectContaining({ method: 'POST' })));
    fireEvent.click(screen.getByLabelText('Edit Control Plane'));
    dialog = await openDialog('Edit project');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Control Plane 2' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save project' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1', expect.objectContaining({ method: 'PATCH' })));
    fireEvent.click(screen.getByLabelText('Manage Control Plane access'));
    expect(screen.getByText('Managing project Control Plane')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Close project access'));
  });

  it('surfaces workspace and mutation failures and ordinary-user empty states', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method) throw new Error('Mutation denied');
      return workspaceResponse(path) as never;
    });
    const membership = renderRoute(<OrganizationMembershipPage />);
    expect(await screen.findByText('Team · Platform')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Add direct organization member'), { target: { value: 'user-2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add member' }));
    expect(await screen.findByText('Mutation denied')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'New team' }));
    const dialog = await openDialog('Create team');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Quality' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create team' }));
    expect(await within(dialog).findByText('Mutation denied')).toBeInTheDocument();
    membership.unmount();

    apiMock.mockReset();
    apiMock.mockRejectedValue(new Error('Workspace offline'));
    const failed = renderRoute(<OrganizationOverviewPage />);
    expect(await screen.findByText('Workspace offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    failed.unmount();

    role = 'user';
    apiMock.mockImplementation(async (path) => {
      if (path === '/organizations/org-1') return { organization } as never;
      if (path.endsWith('/memberships')) return { memberships: [] } as never;
      if (path.endsWith('/teams')) return { teams: [] } as never;
      return { projects: [] } as never;
    });
    const emptyMembership = renderRoute(<OrganizationMembershipPage />);
    expect(await screen.findByText('No organization members yet.')).toBeInTheDocument();
    expect(screen.getByText('No teams yet.')).toBeInTheDocument();
    emptyMembership.unmount();
    renderRoute(<OrganizationProjectsPage />);
    expect(await screen.findByText('No projects here yet')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New project' })).toBeEnabled();
  });

  it('reports directory, removal, organization, and project save failures', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/admin/users') throw new Error('Directory offline');
      if (options?.method === 'DELETE') throw new Error('Removal denied');
      return workspaceResponse(path) as never;
    });
    const membership = renderRoute(<OrganizationMembershipPage />);
    expect(await screen.findByText('Directory offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    fireEvent.click(screen.getByLabelText('Remove Owner from organization'));
    expect(await screen.findByText('Removal denied')).toBeInTheDocument();
    membership.unmount();

    apiMock.mockImplementation(async (path, options) => {
      if (options?.method) throw new Error('Save denied');
      return workspaceResponse(path) as never;
    });
    const overview = renderRoute(<OrganizationOverviewPage />);
    await screen.findByText('Members', { exact: true });
    fireEvent.click(screen.getByRole('button', { name: 'Edit organization' }));
    let dialog = await openDialog('Edit organization');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save organization' }));
    expect(await within(dialog).findByText('Save denied')).toBeInTheDocument();
    overview.unmount();

    renderRoute(<OrganizationProjectsPage />);
    await screen.findByText('Control Plane');
    fireEvent.click(screen.getByRole('button', { name: 'New project' }));
    dialog = await openDialog('Create project');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Denied project' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create project' }));
    expect(await within(dialog).findByText('Save denied')).toBeInTheDocument();
  });

  it('closes every organization and project form without saving', async () => {
    const list = renderRoute(<OrganizationsPage />, '/organizations');
    await screen.findByText('Engineering');
    fireEvent.click(screen.getByRole('button', { name: 'New organization' }));
    let dialog = await openDialog('Create organization');
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
    list.unmount();

    const overview = renderRoute(<OrganizationOverviewPage />);
    await screen.findByText('Members', { exact: true });
    fireEvent.click(screen.getByRole('button', { name: 'Edit organization' }));
    dialog = await openDialog('Edit organization');
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
    overview.unmount();

    const membership = renderRoute(<OrganizationMembershipPage />);
    await screen.findByText('Team · Platform');
    fireEvent.click(screen.getByRole('button', { name: 'New team' }));
    dialog = await openDialog('Create team');
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
    membership.unmount();

    renderRoute(<OrganizationProjectsPage />);
    await screen.findByText('Control Plane');
    fireEvent.click(screen.getByRole('button', { name: 'New project' }));
    dialog = await openDialog('Create project');
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
    fireEvent.click(screen.getByLabelText('Edit Control Plane'));
    dialog = await openDialog('Edit project');
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
  });

  it('renders retryable errors on membership and project subpages', async () => {
    apiMock.mockRejectedValue(new Error('Workspace offline'));
    const membership = renderRoute(<OrganizationMembershipPage />);
    expect(await screen.findByText('Workspace offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    membership.unmount();
    renderRoute(<OrganizationProjectsPage />);
    expect(await screen.findByText('Workspace offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  });
});
