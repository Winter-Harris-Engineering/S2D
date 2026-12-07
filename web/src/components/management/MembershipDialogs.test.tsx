import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import type { Organization, Team, User } from '../../types';
import { OrganizationMembersDialog, TeamMembersDialog } from './MembershipDialogs';

vi.mock('../../api', () => ({ api: vi.fn() }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return {
    ...actual,
    Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}><option key="empty" value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>,
  };
});
const apiMock = vi.mocked(api);
const organization: Organization = { id: 'org-1', name: 'Engineering', slug: 'engineering', createdAt: '2026-01-01T00:00:00Z' };
const team: Team = { id: 'team-1', organizationId: 'org-1', name: 'Platform', slug: 'platform', createdAt: organization.createdAt };
const member: User = { id: 'user-1', displayName: 'Member', email: 'member@example.com', role: 'user', disabled: false, createdAt: organization.createdAt };
const candidate: User = { ...member, id: 'user-2', displayName: 'Candidate', email: 'candidate@example.com' };

describe('membership dialogs', () => {
  beforeEach(() => apiMock.mockReset());

  it('manages direct organization members', async () => {
    apiMock.mockImplementation(async (path) => path === '/admin/organizations/org-1/members' ? { users: [member] } as never : undefined as never);
    render(<MantineProvider><OrganizationMembersDialog organization={organization} users={[member, candidate]} onClose={vi.fn()} /></MantineProvider>);
    expect(await screen.findByText('member@example.com')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Add direct member'), { target: { value: 'user-2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1/members/user-2', { method: 'PUT' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove Member from organization' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1/members/user-1', { method: 'DELETE' }));
  });

  it('shows empty team membership, mutation errors, load errors, and closed state', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (options?.method) throw new Error('Membership denied');
      if (path === '/admin/teams/team-1/members') return { users: [] } as never;
      return undefined as never;
    });
    const { unmount } = render(<MantineProvider><TeamMembersDialog team={team} users={[candidate]} onClose={vi.fn()} /></MantineProvider>);
    expect(await screen.findByText('No members yet.')).toBeInTheDocument();
    const teamDialog = screen.getByRole('dialog', { name: 'Team members · Platform' });
    fireEvent.change(within(teamDialog).getByLabelText('Add team member'), { target: { value: 'user-2' } });
    fireEvent.click(within(teamDialog).getByRole('button', { name: 'Add' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Membership denied');
    unmount();
    apiMock.mockRejectedValue(new Error('Directory offline'));
    render(<MantineProvider><TeamMembersDialog team={team} users={[]} onClose={vi.fn()} /></MantineProvider>);
    expect(await screen.findByRole('alert')).toHaveTextContent('Directory offline');
    const callsBeforeRetry = apiMock.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(callsBeforeRetry));
    unmount();
    apiMock.mockReset();
    render(<MantineProvider><TeamMembersDialog team={null} users={[]} onClose={vi.fn()} /></MantineProvider>);
    expect(apiMock).not.toHaveBeenCalled();
  });
});
