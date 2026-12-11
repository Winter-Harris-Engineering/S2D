import { MantineProvider } from '@mantine/core';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { ProjectsPage } from './ProjectsPage';

let role: 'admin' | 'user' = 'admin';
vi.mock('../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('../auth', () => ({ useAuth: () => ({ user: { role } }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('../components/management/ProjectMembersDialog', () => ({ ProjectMembersDialog: ({ project, onClose }: { project: { name: string } | null; onClose(): void }) => project ? <div>Managing {project.name}<button onClick={onClose}>Close access</button></div> : null }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return { ...actual, Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}><option key="empty" value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label> };
});

const apiMock = vi.mocked(api);
const organization = { id: 'org-1', name: 'Engineering', slug: 'engineering', createdAt: '2026-01-01T00:00:00Z' };
const project = { id: 'project-1', organizationId: 'org-1', name: 'Control Plane', slug: 'control-plane', description: 'Core services', ownerId: 'owner-1', currentRole: 'owner' as const, createdAt: organization.createdAt };

function load(path: string) {
  if (path === '/projects') return { projects: [project] };
  if (path === '/organizations') return { organizations: [organization] };
  return undefined;
}
function renderPage() { return render(<MantineProvider><MemoryRouter><ProjectsPage /></MemoryRouter></MantineProvider>); }

describe('ProjectsPage', () => {
  beforeEach(() => { cleanup(); role = 'admin'; apiMock.mockReset(); apiMock.mockImplementation(async (path) => load(path) as never); });

  it('lists projects, manages access, and creates an organization project', async () => {
    renderPage();
    expect(await screen.findByText('Control Plane')).toBeInTheDocument();
    expect(screen.getByText('Engineering')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Manage Control Plane'));
    expect(screen.getByText('Managing Control Plane')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Close access'));
    fireEvent.click(screen.getByRole('button', { name: 'New project' }));
    const createDialog = await screen.findByRole('dialog', { name: 'Create a project' });
    fireEvent.change(within(createDialog).getByLabelText('Name'), { target: { value: 'Release Train' } });
    fireEvent.change(within(createDialog).getByLabelText('Organization'), { target: { value: 'org-1' } });
    fireEvent.change(within(createDialog).getByLabelText('Description'), { target: { value: 'Ship releases' } });
    fireEvent.click(within(createDialog).getByRole('button', { name: 'Create project' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects', expect.objectContaining({ method: 'POST', body: expect.stringContaining('Release Train') })));
  });

  it('reports creation and loading failures and shows the organization prerequisite', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/projects' && options?.method === 'POST') throw new Error('Duplicate project');
      return load(path) as never;
    });
    const page = renderPage();
    expect(await screen.findByText('Control Plane')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'New project' }));
    const createDialog = await screen.findByRole('dialog', { name: 'Create a project' });
    fireEvent.change(within(createDialog).getByLabelText('Name'), { target: { value: 'Control Plane' } });
    fireEvent.change(within(createDialog).getByLabelText('Organization'), { target: { value: 'org-1' } });
    fireEvent.click(within(createDialog).getByRole('button', { name: 'Create project' }));
    expect(await screen.findByText('Duplicate project')).toBeInTheDocument();
    page.unmount();

    apiMock.mockReset();
    apiMock.mockRejectedValue(new Error('Projects offline'));
    renderPage();
    expect(await screen.findByText('Projects offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(2));
  });

  it('opens a board from its card while the settings button opens the management dialog', async () => {
    render(<MantineProvider><MemoryRouter initialEntries={['/projects']}><Routes><Route path="/projects" element={<ProjectsPage />} /><Route path="/projects/:projectID" element={<span>Board route</span>} /></Routes></MemoryRouter></MantineProvider>);
    const link = await screen.findByRole('link', { name: 'Open board for Control Plane' });
    expect(link).toHaveAttribute('href', '/projects/project-1');
    // The link's ::after covers the card, so a click anywhere on it opens the board.
    expect(link).toHaveClass('project-card-link');
    const card = link.closest('.project-card') as HTMLElement;
    expect(within(card).getAllByRole('link')).toHaveLength(1);
    const settings = within(card).getByRole('button', { name: 'Manage Control Plane' });
    expect(settings).toHaveClass('project-card-action');
    fireEvent.click(settings);
    expect(screen.getByText('Managing Control Plane')).toBeInTheDocument();
    expect(screen.queryByText('Board route')).not.toBeInTheDocument();
    fireEvent.click(link);
    expect(await screen.findByText('Board route')).toBeInTheDocument();
  });

  it('shows empty states and limits access management to owners and admins', async () => {
    role = 'user';
    apiMock.mockImplementation(async (path) => path === '/projects' ? { projects: [{ ...project, description: '', currentRole: 'viewer' }] } as never : { organizations: [organization] } as never);
    const page = renderPage();
    expect(await screen.findByText('No description yet.')).toBeInTheDocument();
    expect(screen.queryByLabelText('Manage Control Plane')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open board for Control Plane' })).toHaveAttribute('href', '/projects/project-1');
    page.unmount();
    apiMock.mockImplementation(async (path) => path === '/projects' ? { projects: [] } as never : { organizations: [] } as never);
    renderPage();
    expect(await screen.findByText('Organization required')).toBeInTheDocument();
    expect(screen.getByText('Your project list is clear')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New project' })).toBeDisabled();
  });
});
