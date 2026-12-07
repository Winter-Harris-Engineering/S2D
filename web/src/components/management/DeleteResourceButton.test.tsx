import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import { DeleteResourceButton } from './DeleteResourceButton';

const notify = vi.hoisted(() => vi.fn());
vi.mock('../../api', () => ({ api: vi.fn() }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: notify } }));
const apiMock = vi.mocked(api);

describe('DeleteResourceButton', () => {
  beforeEach(() => { apiMock.mockReset(); notify.mockReset(); vi.restoreAllMocks(); });

  it('cancels or deletes an organization safely', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true);
    const deleted = vi.fn();
    render(<MantineProvider><DeleteResourceButton endpoint="/admin/organizations/org-1" name="Engineering" kind="organization" onDeleted={deleted} /></MantineProvider>);
    fireEvent.click(screen.getByRole('button', { name: 'Delete organization' }));
    expect(apiMock).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Delete organization' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/organizations/org-1', { method: 'DELETE' }));
    expect(deleted).toHaveBeenCalled();
    expect(confirm.mock.calls[0][0]).toContain('no teams or projects');
  });

  it('renders compact team deletion and reports an API failure', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true);
    apiMock.mockRejectedValue(new Error('Team still in use'));
    render(<MantineProvider><DeleteResourceButton endpoint="/admin/teams/team-1" name="Platform" kind="team" compact onDeleted={vi.fn()} /></MantineProvider>);
    fireEvent.click(screen.getByLabelText('Delete Platform'));
    await waitFor(() => expect(notify).toHaveBeenCalledWith({ color: 'red', message: 'Team still in use' }));
  });
});
