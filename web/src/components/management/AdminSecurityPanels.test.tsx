import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import type { AuditEvent } from '../../extendedTypes';
import type { User } from '../../types';
import { AuditPanel, ResetPasswordDialog } from './AdminSecurityPanels';

const notify = vi.hoisted(() => vi.fn());
vi.mock('../../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: notify } }));

const apiMock = vi.mocked(api);
const user: User = { id: 'user-1', displayName: 'Alex', email: 'alex@example.com', role: 'user', disabled: false, createdAt: '2026-01-01T00:00:00Z' };

describe('AdminSecurityPanels', () => {
  beforeEach(() => { apiMock.mockReset(); notify.mockReset(); });

  it('validates and completes an administrator password reset', async () => {
    const close = vi.fn();
    render(<MantineProvider><ResetPasswordDialog user={user} onClose={close} /></MantineProvider>);
    const dialog = await screen.findByRole('dialog', { name: 'Reset password · Alex' });
    fireEvent.change(within(dialog).getByLabelText('Temporary password'), { target: { value: 'temporary-password' } });
    fireEvent.change(within(dialog).getByLabelText('Confirm temporary password'), { target: { value: 'different-password' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reset password' }));
    expect(await within(dialog).findByText('Passwords do not match')).toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText('Confirm temporary password'), { target: { value: 'temporary-password' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reset password' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/users/user-1/reset-password', expect.objectContaining({ method: 'POST', body: JSON.stringify({ password: 'temporary-password' }) })));
    expect(notify).toHaveBeenCalledWith(expect.objectContaining({ color: 'teal' }));
    expect(close).toHaveBeenCalled();
  });

  it('reports password reset errors and clears fields when the target changes', async () => {
    apiMock.mockRejectedValue(new Error('Reset denied'));
    const { rerender } = render(<MantineProvider><ResetPasswordDialog user={user} onClose={vi.fn()} /></MantineProvider>);
    let dialog = await screen.findByRole('dialog', { name: 'Reset password · Alex' });
    fireEvent.change(within(dialog).getByLabelText('Temporary password'), { target: { value: 'temporary-password' } });
    fireEvent.change(within(dialog).getByLabelText('Confirm temporary password'), { target: { value: 'temporary-password' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reset password' }));
    expect(await within(dialog).findByText('Reset denied')).toBeInTheDocument();
    rerender(<MantineProvider><ResetPasswordDialog user={{ ...user, id: 'user-2', displayName: 'Taylor' }} onClose={vi.fn()} /></MantineProvider>);
    dialog = await screen.findByRole('dialog', { name: 'Reset password · Taylor' });
    expect(within(dialog).getByLabelText('Temporary password')).toHaveValue('');
  });

  it('pages and searches attributed and system audit events on the server', async () => {
    const events: AuditEvent[] = [
      { id: 'event-1', actor: user, action: 'user.updated', targetType: 'user', targetId: 'user-2', targetName: 'Taylor', detail: 'Role admin', createdAt: '2026-01-02T00:00:00Z' },
      { id: 'event-2', action: 'system.started', targetType: 'system', targetId: 's2d', targetName: 's2d', detail: 'Ready', createdAt: '2026-01-01T00:00:00Z' },
    ];
    apiMock.mockImplementation(async (path) => {
      if (path.includes('q=missing')) return { events: [], page: { total: 0 } } as never;
      if (path.includes('q=Taylor')) return { events: [events[0]], page: { total: 1 } } as never;
      if (path.includes('cursor=MQ')) return { events: [events[1]], page: { total: 2 } } as never;
      return { events: [events[0]], page: { total: 2, nextCursor: 'MQ' } } as never;
    });
    render(<MantineProvider><AuditPanel /></MantineProvider>);
    expect(await screen.findByText('Alex')).toBeInTheDocument();
    expect(screen.getByText('Page 1 · 2 matching events')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(await screen.findByText('System')).toBeInTheDocument();
    expect(screen.getByText('Page 2 · 2 matching events')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Previous' }));
    expect(await screen.findByText('Alex')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Search audit events'), { target: { value: 'Taylor' } });
    fireEvent.click(screen.getByRole('button', { name: /^Search$/ }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/audit?limit=50&q=Taylor'));
    expect(await screen.findByText('user.updated')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Search audit events'), { target: { value: 'missing' } });
    fireEvent.click(screen.getByRole('button', { name: /^Search$/ }));
    expect(await screen.findByText('No audit events match this search.')).toBeInTheDocument();
    const beforeRefresh = apiMock.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(beforeRefresh));
  });

  it('retries an audit page after a server error', async () => {
    apiMock.mockRejectedValueOnce(new Error('Audit offline')).mockResolvedValue({ events: [], page: { total: 0 } } as never);
    render(<MantineProvider><AuditPanel /></MantineProvider>);
    expect(await screen.findByText('Audit offline')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No audit events match this search.')).toBeInTheDocument();
  });
});
