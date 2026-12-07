import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { DashboardPage } from './DashboardPage';

vi.mock('../api', () => ({ api: vi.fn() }));
vi.mock('../auth', () => ({ useAuth: () => ({ user: { displayName: 'Alex Smith' } }) }));

const apiMock = vi.mocked(api);

function renderDashboard() {
  return render(<MantineProvider><MemoryRouter><DashboardPage /></MemoryRouter></MantineProvider>);
}

describe('DashboardPage', () => {
  beforeEach(() => apiMock.mockReset());

  it('shows accurate project context without exposing technical slugs', async () => {
    apiMock.mockImplementation(async (path) => {
      if (path === '/projects') return { projects: [{ id: 'project-id', organizationId: 'org-id', name: 'Control Plane', slug: 'control-plane', description: '', ownerId: 'user-id', currentRole: 'owner', createdAt: '2026-09-17T12:00:00Z' }] } as never;
      if (path === '/organizations') return { organizations: [{ id: 'org-id', name: 'Engineering', slug: 'engineering', createdAt: '2026-09-17T12:00:00Z' }] } as never;
      return { teams: [] } as never;
    });

    renderDashboard();

    expect(await screen.findByRole('heading', { name: 'Your projects' })).toBeInTheDocument();
    expect(await screen.findByText('Control Plane')).toBeInTheDocument();
    expect(screen.getByText('Engineering')).toBeInTheDocument();
    expect(screen.queryByText('control-plane')).not.toBeInTheDocument();
  });

  it('surfaces loading failures with a retry action', async () => {
    apiMock.mockRejectedValueOnce(new Error('Service unavailable')).mockImplementation(async (path) => path === '/projects' ? { projects: [] } as never : path === '/organizations' ? { organizations: [] } as never : { teams: [] } as never);

    renderDashboard();

    expect(await screen.findByRole('alert')).toHaveTextContent('Service unavailable');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(1));
  });
});
