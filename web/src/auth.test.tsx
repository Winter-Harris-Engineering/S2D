import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from './api';
import { AuthProvider, useAuth } from './auth';

vi.mock('./api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
const apiMock = vi.mocked(api);
const user = { id: 'user-1', displayName: 'Alex', email: 'alex@example.com', role: 'admin' as const, disabled: false, createdAt: '2026-01-01T00:00:00Z' };

function Probe() {
  const auth = useAuth();
  return <div>
    <span>{auth.setupRequired ? 'setup' : auth.user?.displayName ?? 'anonymous'}</span>
    <button onClick={() => void auth.login('login@example.com', 'password')}>login</button>
    <button onClick={() => void auth.bootstrap({ setupToken: 'token-from-log', displayName: 'Bootstrap', email: 'bootstrap@example.com', password: 'password' })}>bootstrap</button>
    <button onClick={() => void auth.refresh()}>refresh</button>
    <button onClick={() => void auth.logout()}>logout</button>
  </div>;
}

describe('authentication context', () => {
  beforeEach(() => apiMock.mockReset());

  it('loads the current identity and performs every session action', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path === '/setup') return { setupRequired: false, user } as never;
      if (path === '/me') return { user: { ...user, displayName: 'Refreshed' } } as never;
      if (path === '/auth/login') return { user: { ...user, displayName: 'Logged in' } } as never;
      if (path === '/auth/logout') return undefined as never;
      return undefined as never;
    });
    render(<MantineProvider><AuthProvider><Probe /></AuthProvider></MantineProvider>);
    expect(await screen.findByText('Refreshed')).toBeInTheDocument();
    fireEvent.click(screen.getByText('login'));
    expect(await screen.findByText('Logged in')).toBeInTheDocument();
    fireEvent.click(screen.getByText('refresh'));
    expect(await screen.findByText('Refreshed')).toBeInTheDocument();
    fireEvent.click(screen.getByText('logout'));
    expect(await screen.findByText('anonymous')).toBeInTheDocument();

    apiMock.mockImplementation(async (path) => path === '/setup' ? { user: { ...user, displayName: 'Bootstrap' } } as never : undefined as never);
    fireEvent.click(screen.getByText('bootstrap'));
    expect(await screen.findByText('Bootstrap')).toBeInTheDocument();
    expect(apiMock).toHaveBeenCalledWith('/setup', expect.objectContaining({ method: 'POST' }));
  });

  it('supports first-time setup and ignores a failed optional identity lookup', async () => {
    apiMock.mockResolvedValueOnce({ setupRequired: true } as never);
    const first = render(<MantineProvider><AuthProvider><Probe /></AuthProvider></MantineProvider>);
    expect(await screen.findByText('setup')).toBeInTheDocument();
    first.unmount();
    apiMock.mockResolvedValueOnce({ setupRequired: false } as never).mockRejectedValueOnce(new Error('signed out'));
    render(<MantineProvider><AuthProvider><Probe /></AuthProvider></MantineProvider>);
    expect(await screen.findByText('anonymous')).toBeInTheDocument();
  });

  it('rejects use outside its provider', () => {
    function Invalid() { useAuth(); return null; }
    expect(() => render(<Invalid />)).toThrow('useAuth must be used inside AuthProvider');
  });
});
