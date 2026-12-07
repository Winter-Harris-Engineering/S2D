import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { AccountPage } from './AccountPage';

const refresh = vi.fn();

vi.mock('../api', () => ({
  api: vi.fn(),
  jsonBody: (value: unknown) => ({ headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value) }),
}));
vi.mock('../auth', () => ({
  useAuth: () => ({
    user: { id: 'user-id', displayName: 'Alex Smith', email: 'alex@example.com', role: 'admin', disabled: false, createdAt: '2026-09-17T12:00:00Z' },
    refresh,
  }),
}));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));

const apiMock = vi.mocked(api);

function renderAccount() {
  return render(<MantineProvider><MemoryRouter><AccountPage /></MemoryRouter></MantineProvider>);
}

describe('AccountPage', () => {
  beforeEach(() => { apiMock.mockReset(); refresh.mockReset(); });

  it('shows browser and CLI sessions and saves profile changes', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path === '/account/sso') return { linked: false, enabled: false, passwordLogin: true } as never;
      if (path === '/account/sessions') return { sessions: [
        { id: 'browser', kind: 'browser', current: true, createdAt: '2026-09-17T12:00:00Z', expiresAt: '2026-09-18T12:00:00Z' },
        { id: 'cli', kind: 'cli', current: false, createdAt: '2026-09-17T13:00:00Z', expiresAt: '2026-12-17T13:00:00Z' },
      ] } as never;
      return undefined as never;
    });
    renderAccount();
    expect(await screen.findByText('s2d CLI')).toBeInTheDocument();
    expect(screen.getByText('Current')).toBeInTheDocument();
    fireEvent.change(screen.getByRole('textbox', { name: /Display name/ }), {
      target: { value: 'Alex Updated' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/account/profile', expect.objectContaining({ method: 'PATCH' })));
    expect(refresh).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/account/sessions/cli', { method: 'DELETE' }));
    fireEvent.click(screen.getByRole('button', { name: 'Revoke other sessions' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/account/sessions', { method: 'DELETE' }));
  });

  it('validates and changes the password and reports profile failures', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/account/sso') return { linked: false, enabled: false, passwordLogin: true } as never;
      if (path === '/account/sessions') return { sessions: [] } as never;
      if (path === '/account/profile' && options?.method === 'PATCH') throw new Error('Email already used');
      return undefined as never;
    });
    renderAccount();
    await screen.findByText('Active sessions');
    fireEvent.change(screen.getByLabelText(/Display name/), { target: { value: 'A' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));
    expect(await screen.findByText('Use at least 2 characters')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/Display name/), { target: { value: 'Alex Updated' } });
    fireEvent.change(screen.getByLabelText(/Email/), { target: { value: 'updated@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));
    expect(await screen.findByText('Email already used')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Update password' }));
    expect(await screen.findByText('Enter your current password')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Current password'), { target: { value: 'old-password' } });
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'new-password-123' } });
    fireEvent.change(screen.getByLabelText('Confirm new password'), { target: { value: 'new-password-123' } });
    fireEvent.click(screen.getByRole('button', { name: 'Update password' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/account/password', expect.objectContaining({ method: 'POST' })));
  });

  it('reports password and session-revocation failures', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/account/sso') return { linked: false, enabled: true, passwordLogin: true } as never;
      if (path === '/account/sessions' && !options?.method) return { sessions: [
        { id: 'browser', kind: 'browser', current: true, createdAt: '2026-09-17T12:00:00Z', expiresAt: '2026-09-18T12:00:00Z' },
        { id: 'cli/error', kind: 'cli', current: false, createdAt: '2026-09-17T13:00:00Z', expiresAt: '2026-12-17T13:00:00Z' },
      ] } as never;
      if (path === '/account/password') throw new Error('Wrong password');
      if (path.startsWith('/account/sessions')) throw new Error('Revoke denied');
      return undefined as never;
    });
    renderAccount();
    expect(await screen.findByText('s2d CLI')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Current password'), { target: { value: 'old-password' } });
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'new-password-123' } });
    fireEvent.change(screen.getByLabelText('Confirm new password'), { target: { value: 'new-password-123' } });
    fireEvent.click(screen.getByRole('button', { name: 'Update password' }));
    expect(await screen.findByText('Wrong password')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    expect(await screen.findByText('Revoke denied')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Revoke other sessions' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/account/sessions', { method: 'DELETE' }));
  });

  it('shows a retryable session error', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path === '/account/sso') return { linked: false, enabled: false, passwordLogin: true } as never;
      throw new Error('Sessions offline');
    });
    renderAccount();
    expect(await screen.findByRole('alert')).toHaveTextContent('Sessions offline');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.filter(([path]) => path === '/account/sessions')).toHaveLength(2));
  });

  it('keeps the SSO account profile limited to name and email and omits password changes', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path === '/account/sso') return { linked: true, enabled: true, passwordLogin: false } as never;
      if (path === '/account/sessions') return { sessions: [] } as never;
      return undefined as never;
    });
    renderAccount();
    expect(await screen.findByText('Connected')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Password' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Update password' })).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Current password')).not.toBeInTheDocument();
    const profile = screen.getByRole('button', { name: 'Save profile' }).closest('form')!;
    expect(within(profile).getAllByRole('textbox')).toHaveLength(2);
    fireEvent.change(within(profile).getByRole('textbox', { name: /Display name/ }), { target: { value: 'Taylor Updated' } });
    fireEvent.change(within(profile).getByRole('textbox', { name: /Email/ }), { target: { value: 'taylor@example.com' } });
    fireEvent.click(within(profile).getByRole('button', { name: 'Save profile' }));
    await waitFor(() => expect(refresh).toHaveBeenCalledOnce());
    expect(apiMock).toHaveBeenCalledWith('/account/profile', expect.objectContaining({
      method: 'PATCH', body: JSON.stringify({ displayName: 'Taylor Updated', email: 'taylor@example.com' }),
    }));
    expect(apiMock.mock.calls.some(([path]) => path === '/account/password')).toBe(false);
  });
});
