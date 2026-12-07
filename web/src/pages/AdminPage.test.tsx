import { MantineProvider } from '@mantine/core';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { api } from '../api';
import type { UpdateStatus } from '../components/management/UpdatesPanel';
import { AdminPage } from './AdminPage';
import { SSOConfigurationPage } from './SSOConfigurationPage';

const notify = vi.hoisted(() => vi.fn());
vi.mock('../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: notify } }));
vi.mock('../components/management/MembershipDialogs', () => ({
  OrganizationMembersDialog: ({ organization, onClose }: { organization: { name: string } | null; onClose(): void }) => organization ? <div>Organization dialog {organization.name}<button onClick={onClose}>Close organization members</button></div> : null,
  TeamMembersDialog: ({ team, onClose }: { team: { name: string } | null; onClose(): void }) => team ? <div>Team dialog {team.name}<button onClick={onClose}>Close team members</button></div> : null,
}));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return { ...actual, Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}>{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label> };
});

const apiMock = vi.mocked(api);
const createdAt = '2026-01-01T00:00:00Z';
const user = { id: 'user-1', displayName: 'Alex', email: 'alex@example.com', role: 'user' as const, disabled: false, createdAt };
const organization = { id: 'org-1', name: 'Engineering', slug: 'engineering', createdAt };
const team = { id: 'team-1', organizationId: 'org-1', name: 'Platform', slug: 'platform', createdAt };
function response(path: string) {
  const clean = path.split("?")[0];
  if (clean === '/admin/users') return { users: [user] };
  if (clean === '/organizations') return { organizations: [organization] };
  if (clean === '/teams') return { teams: [team] };
  if (clean === '/admin/audit') return { events: [], page: { total: 0 } };
  return undefined;
}

describe('AdminPage', () => {
  beforeEach(() => { apiMock.mockReset(); notify.mockReset(); apiMock.mockImplementation(async (path) => response(path) as never); });

  const official = 'https://github.com/Winter-Harris-Engineering/S2D';
  const updateStatus = (changes: Partial<UpdateStatus> = {}): UpdateStatus => ({ currentVersion: '0.1.0', repository: official, defaultRepository: official, automaticChecks: true, tokenConfigured: false, lastChecked: null, latestVersion: null, updateAvailable: false, releaseUrl: null, error: null, ...changes });
  const openUpdates = async () => {
    render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    fireEvent.click(await screen.findByRole('tab', { name: /^Updates/ }));
  };

  it('shows an available update with the host command and its release notes', async () => {
    apiMock.mockImplementation(async (path) => path === '/admin/updates'
      ? updateStatus({ latestVersion: '0.2.0', updateAvailable: true, lastChecked: createdAt, releaseUrl: `${official}/releases/tag/v0.2.0` }) as never
      : response(path) as never);
    await openUpdates();
    expect(await screen.findByText('S2D 0.2.0 is available')).toBeInTheDocument();
    expect(screen.getByLabelText('Update available')).toBeInTheDocument();
    expect(screen.getByText('./update-s2d.sh')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Release notes' })).toHaveAttribute('href', `${official}/releases/tag/v0.2.0`);
    expect(screen.getByText(/^Last checked/)).toBeInTheDocument();
    expect(screen.queryByText('S2D is up to date.')).not.toBeInTheDocument();
  });

  it('checks for updates, turns off automatic checks, and changes the release repository', async () => {
    let state = updateStatus();
    apiMock.mockImplementation(async (path, options) => {
      const body = options?.body ? JSON.parse(String(options.body)) : undefined;
      if (path === '/admin/updates') return state as never;
      if (path === '/admin/updates/check') { state = { ...state, latestVersion: '0.1.0', lastChecked: createdAt }; return state as never; }
      if (path === '/admin/updates/settings') { state = { ...state, ...body }; return state as never; }
      return response(path) as never;
    });
    await openUpdates();
    fireEvent.click(await screen.findByRole('button', { name: 'Check for updates' }));
    expect(await screen.findByText('S2D is up to date.')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Release notes' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('switch', { name: /^Check for updates automatically/ }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/updates/settings', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ repository: official, automaticChecks: false }) })));
    await waitFor(() => expect(screen.getByRole('switch', { name: /^Check for updates automatically/ })).not.toBeChecked());
    expect(screen.queryByRole('button', { name: 'Use the official repository' })).not.toBeInTheDocument();
    const repository = screen.getByRole('textbox', { name: 'Release repository' });
    expect(screen.getByRole('button', { name: 'Save repository' })).toBeDisabled();
    fireEvent.change(repository, { target: { value: ' https://ghes.example.com/team/s2d ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save repository' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/updates/settings', expect.objectContaining({ body: JSON.stringify({ repository: 'https://ghes.example.com/team/s2d', automaticChecks: false }) })));
    fireEvent.click(await screen.findByRole('button', { name: 'Use the official repository' }));
    await waitFor(() => expect(repository).toHaveValue(official));
  });

  it('saves and removes an access token without showing it again', async () => {
    let configured = false;
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/admin/updates') return updateStatus({ tokenConfigured: configured }) as never;
      if (path === '/admin/updates/token') { configured = options?.method === 'PUT'; return {} as never; }
      return response(path) as never;
    });
    await openUpdates();
    const save = await screen.findByRole('button', { name: 'Save token' });
    expect(save).toBeDisabled();
    const token = screen.getByLabelText('Access token') as HTMLInputElement;
    fireEvent.change(token, { target: { value: ' private-test-token ' } });
    fireEvent.click(save);
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/updates/token', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ token: 'private-test-token' }) })));
    expect(await screen.findByText("An access token is saved for this repository's host.")).toBeInTheDocument();
    expect(token).toHaveValue('');
    fireEvent.click(screen.getByRole('button', { name: 'Remove token' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/updates/token', expect.objectContaining({ method: 'DELETE' })));
    await waitFor(() => expect(screen.queryByText("An access token is saved for this repository's host.")).not.toBeInTheDocument());
  });

  it('shows check errors and failed requests without affecting other administration tabs', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path === '/admin/updates') return updateStatus({ error: 'the release source could not be reached' }) as never;
      if (path === '/admin/updates/check') throw new Error('Check rejected');
      if (path === '/admin/updates/settings') throw 'offline';
      return response(path) as never;
    });
    await openUpdates();
    expect(await screen.findByText('the release source could not be reached')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Check for updates' }));
    expect(await screen.findByText('Check rejected')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('switch', { name: /^Check for updates automatically/ }));
    expect(await screen.findByText('Update request failed')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: 'Users' }));
    expect(screen.getByText('alex@example.com')).toBeInTheDocument();
  });

  it.each([
    ['an error', new Error('Updates unavailable'), 'Updates unavailable'],
    ['a non-Error failure', 'unavailable', 'Update status is unavailable'],
    ['an empty response', undefined, 'Update status is unavailable'],
  ])('reports unavailable update status after %s', async (_, outcome, message) => {
    apiMock.mockImplementation(async (path) => {
      if (path !== '/admin/updates') return response(path) as never;
      if (outcome === undefined) return undefined as never;
      throw outcome;
    });
    await openUpdates();
    expect(await screen.findByText(message)).toBeInTheDocument();
  });

  it('refreshes update status while Administration remains open', async () => {
    const timer = vi.spyOn(window, 'setInterval');
    render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    await waitFor(() => expect(apiMock.mock.calls.some(([path]) => path === '/admin/updates')).toBe(true));
    const refresh = timer.mock.calls.find(([, delay]) => delay === 30000)?.[0] as (() => void) | undefined;
    expect(refresh).toBeDefined();
    await act(async () => { refresh?.(); });
    await waitFor(() => expect(apiMock.mock.calls.filter(([path]) => path === '/admin/updates').length).toBe(2));
    timer.mockRestore();
  });

  it('manages users and creates each administrative resource', async () => {
    render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    expect(await screen.findByText('alex@example.com')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'SSO Configuration' })).toHaveAttribute('href', '/admin/sso');
    const row = screen.getByText('alex@example.com').closest('tr') as HTMLElement;
    fireEvent.change(within(row).getByRole('combobox'), { target: { value: 'admin' } });
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/users/user-1', expect.objectContaining({ method: 'PATCH', body: expect.stringContaining('admin') })));
    fireEvent.click(within(row).getByRole('switch'));
    await waitFor(() => expect(apiMock.mock.calls.filter(([path]) => path === '/admin/users/user-1').length).toBe(2));
    fireEvent.click(within(row).getByRole('button', { name: 'Reset password' }));
    const resetDialog = await screen.findByRole('dialog', { name: 'Reset password · Alex' });
    fireEvent.click(resetDialog.querySelector('button') as HTMLButtonElement);

    fireEvent.click(screen.getByRole('button', { name: 'Create user' }));
    let dialog = await screen.findByRole('dialog', { name: 'Create user' });
    fireEvent.change(within(dialog).getByLabelText('Display name'), { target: { value: 'Taylor' } });
    fireEvent.change(within(dialog).getByLabelText('Email'), { target: { value: 'taylor@example.com' } });
    fireEvent.change(within(dialog).getByLabelText('Initial password'), { target: { value: 'long-password' } });
    fireEvent.change(within(dialog).getByLabelText('Role'), { target: { value: 'admin' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/users', expect.objectContaining({ method: 'POST' })));

    fireEvent.click(screen.getByRole('tab', { name: 'Organizations' }));
    fireEvent.click(screen.getByRole('button', { name: 'Create organization' }));
    dialog = await screen.findByRole('dialog', { name: 'Create organization' });
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Research' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations', expect.objectContaining({ method: 'POST' })));
    fireEvent.click(screen.getByLabelText('Manage Engineering members'));
    fireEvent.click(screen.getByText('Close organization members'));

    fireEvent.click(screen.getByRole('tab', { name: 'Teams' }));
    fireEvent.click(screen.getByRole('button', { name: 'Create team' }));
    dialog = await screen.findByRole('dialog', { name: 'Create team' });
    fireEvent.change(within(dialog).getByLabelText('Organization'), { target: { value: 'org-1' } });
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Quality' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/teams', expect.objectContaining({ method: 'POST' })));
    fireEvent.click(screen.getByLabelText('Manage Platform members'));
    fireEvent.click(screen.getByText('Close team members'));
    fireEvent.click(screen.getByRole('tab', { name: 'Audit log' }));
    expect(screen.getByText('No audit events match this search.')).toBeInTheDocument();
  });

  it('places deletion after the active switch, cancels, and reloads after confirmation', async () => {
    let removed = false;
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/admin/users/user-1' && options?.method === 'DELETE') { removed = true; return undefined as never; }
      if (path.startsWith('/admin/users') && removed) return { users: [] } as never;
      return response(path) as never;
    });
    render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    const row = (await screen.findByText('alex@example.com')).closest('tr') as HTMLElement;
    const remove = within(row).getByRole('button', { name: 'Delete user' });
    expect(within(row).getByRole('switch').compareDocumentPosition(remove) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(remove);
    let dialog = await screen.findByRole('dialog', { name: 'Delete user' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(removed).toBe(false);
    fireEvent.click(remove);
    dialog = await screen.findByRole('dialog', { name: 'Delete user' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete user' }));
    await waitFor(() => expect(screen.queryByText('alex@example.com')).not.toBeInTheDocument());
    expect(apiMock).toHaveBeenCalledWith('/admin/users/user-1', { method: 'DELETE' });
    expect(notify).toHaveBeenCalledWith(expect.objectContaining({ message: 'Alex deleted' }));
  });

  it('reports update, creation, and loading failures', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/admin/users/user-1' && options?.method === 'PATCH') throw new Error('Update denied');
      if (path === '/admin/users' && options?.method === 'POST') throw new Error('Duplicate email');
      return response(path) as never;
    });
    const page = render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    expect(await screen.findByText('alex@example.com')).toBeInTheDocument();
    const row = screen.getByText('alex@example.com').closest('tr') as HTMLElement;
    fireEvent.change(within(row).getByRole('combobox'), { target: { value: 'admin' } });
    await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.objectContaining({ color: 'red', message: 'Update denied' })));
    fireEvent.click(screen.getByRole('button', { name: 'Create user' }));
    const dialog = await screen.findByRole('dialog', { name: 'Create user' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
    expect(await within(dialog).findByText('Duplicate email')).toBeInTheDocument();
    fireEvent.click(dialog.querySelector('button') as HTMLButtonElement);
    page.unmount();

    apiMock.mockReset();
    apiMock.mockRejectedValue(new Error('Admin offline'));
    render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    expect((await screen.findAllByText('Admin offline')).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(3));
  });

  it('renders empty organization and team collections', async () => {
    apiMock.mockImplementation(async (path) => path.startsWith('/admin/users') ? { users: [] } as never : path.startsWith('/organizations') ? { organizations: [] } as never : path.startsWith('/admin/audit') ? { events: [], page: { total: 0 } } as never : { teams: [] } as never);
    render(<MantineProvider><MemoryRouter><AdminPage /></MemoryRouter></MantineProvider>);
    await screen.findByRole('tab', { name: 'Organizations' });
    fireEvent.click(screen.getByRole('tab', { name: 'Organizations' }));
    expect(screen.getByText('No organizations yet.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: 'Teams' }));
    expect(screen.getByText('No teams yet.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Create team' })).toBeDisabled();
  });

  it('opens SSO configuration from administration and returns through the breadcrumb', async () => {
    apiMock.mockImplementation(async (path) => path === '/admin/sso' ? {
      configuration: { cloud: 'public' as const, enabled: false, tenantId: '', clientId: '' },
      secretConfigured: false, secretAvailable: false,
      redirectUri: 'https://s2d.example.com/api/v1/auth/entra/callback',
    } as never : response(path) as never);
    render(<MantineProvider><MemoryRouter initialEntries={['/admin']}><Routes>
      <Route path="/admin" element={<AdminPage />} />
      <Route path="/admin/sso" element={<SSOConfigurationPage />} />
    </Routes></MemoryRouter></MantineProvider>);
    await screen.findByText('alex@example.com');
    fireEvent.click(screen.getByRole('link', { name: 'SSO Configuration' }));
    expect(await screen.findByRole('heading', { name: 'SSO Configuration', level: 1 })).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'Save configuration' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('link', { name: 'Administration' }));
    expect(await screen.findByRole('heading', { name: 'Administration', level: 1 })).toBeInTheDocument();
    expect(await screen.findByText('alex@example.com')).toBeInTheDocument();
  });
});
