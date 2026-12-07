import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import type { Project } from '../../types';
import { ProjectMembersDialog } from './ProjectMembersDialog';

vi.mock('../../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return {
    ...actual,
    Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}><option key="empty" value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>,
  };
});
const apiMock = vi.mocked(api);
const project: Project = { id: 'project-1', organizationId: 'org-1', name: 'Control Plane', slug: 'control-plane', description: '', ownerId: 'owner-1', currentRole: 'owner', createdAt: '2026-01-01T00:00:00Z' };
const owner = { id: 'owner-1', email: 'owner@example.com', displayName: 'Owner', role: 'user' as const, disabled: false, createdAt: '2026-01-01T00:00:00Z' };
const candidate = { id: 'user-2', email: 'user@example.com', displayName: 'Candidate', role: 'user' as const, disabled: false, createdAt: '2026-01-01T00:00:00Z' };
const team = { id: 'team-1', organizationId: 'org-1', name: 'Platform', slug: 'platform', createdAt: '2026-01-01T00:00:00Z' };

function loadResponses(path: string) {
  if (path.endsWith('/direct-members')) return { members: [{ user: owner, role: 'owner', createdAt: owner.createdAt }] };
  if (path === '/organizations/org-1/members') return { users: [owner, candidate] };
  if (path === '/organizations/org-1/teams') return { teams: [team] };
  if (path.endsWith('/teams')) return { teams: [] };
  return undefined;
}

function renderDialog(value: Project | null = project) {
  return render(<MantineProvider><ProjectMembersDialog project={value} onClose={vi.fn()} /></MantineProvider>);
}

describe('ProjectMembersDialog', () => {
  beforeEach(() => { apiMock.mockReset(); apiMock.mockImplementation(async (path) => loadResponses(path) as never); });

  it('adds and removes direct users and teams', async () => {
    renderDialog();
    expect(await screen.findByText('No teams have access.')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Teams' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'People' })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Add user'), { target: { value: 'user-2' } });
    fireEvent.change(screen.getByLabelText('Role'), { target: { value: 'editor' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add project member' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/members/user-2', expect.objectContaining({ method: 'PUT' })));
    fireEvent.change(screen.getByLabelText('Add team'), { target: { value: 'team-1' } });
    fireEvent.change(screen.getByLabelText('Team role'), { target: { value: 'editor' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add project team' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/teams/team-1', expect.objectContaining({ method: 'PUT' })));
  });

  it('renders granted teams and removable direct people', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path.endsWith('/direct-members')) return { members: [{ user: owner, role: 'owner', createdAt: owner.createdAt }, { user: candidate, role: 'viewer', createdAt: owner.createdAt }] } as never;
      if (path === '/projects/project-1/teams') return { teams: [{ team, role: 'editor', createdAt: owner.createdAt }] } as never;
      return loadResponses(path) as never;
    });
    renderDialog();
    expect(await screen.findByRole('button', { name: 'Remove Platform team access' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove Platform team access' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/teams/team-1', { method: 'DELETE' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove Candidate access' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/members/user-2', { method: 'DELETE' }));
  });

  it('surfaces load and mutation failures and supports a closed state', async () => {
    const { unmount } = renderDialog(null);
    expect(apiMock).not.toHaveBeenCalled();
    unmount();
    apiMock.mockRejectedValue(new Error('Access offline'));
    renderDialog();
    expect(await screen.findByRole('alert')).toHaveTextContent('Access offline');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(4));
  });

  it('reports failures for every access mutation', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method) throw new Error('Access change denied');
      return loadResponses(path) as never;
    });
    const additions = renderDialog();
    expect(await screen.findByText('No teams have access.')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Add user'), { target: { value: 'user-2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add project member' }));
    expect(await screen.findByText('Access change denied')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Add team'), { target: { value: 'team-1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add project team' }));
    await waitFor(() => expect(apiMock.mock.calls.filter(([, options]) => options?.method === 'PUT').length).toBe(2));
    additions.unmount();

    apiMock.mockImplementation(async (path, options) => {
      if (options?.method) throw new Error('Removal denied');
      if (path.endsWith('/direct-members')) return { members: [{ user: owner, role: 'owner', createdAt: owner.createdAt }, { user: candidate, role: 'viewer', createdAt: owner.createdAt }] } as never;
      if (path === '/projects/project-1/teams') return { teams: [{ team, role: 'editor', createdAt: owner.createdAt }] } as never;
      return loadResponses(path) as never;
    });
    renderDialog();
    expect(await screen.findByRole('button', { name: 'Remove Platform team access' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove Platform team access' }));
    expect(await screen.findByText('Removal denied')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove Candidate access' }));
    await waitFor(() => expect(apiMock.mock.calls.filter(([, options]) => options?.method === 'DELETE').length).toBe(2));
  });
});
