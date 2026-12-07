import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import type { Project, ProjectMember } from '../../types';
import { ProjectSettingsDialog } from './ProjectSettingsDialog';

vi.mock('../../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return { ...actual, Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange(event.currentTarget.value || null)}>{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label> };
});

const apiMock = vi.mocked(api);
const createdAt = '2026-01-01T00:00:00Z';
const project: Project = { id: 'project-1', organizationId: 'org-1', name: 'Control Plane', slug: 'control-plane', description: 'Core', ownerId: 'owner-1', currentRole: 'owner', createdAt };
const members: ProjectMember[] = [
  { user: { id: 'owner-1', displayName: 'Owner', email: 'owner@example.com', role: 'user', disabled: false, createdAt }, role: 'owner', createdAt },
  { user: { id: 'user-2', displayName: 'Taylor', email: 'taylor@example.com', role: 'user', disabled: false, createdAt }, role: 'editor', createdAt },
];

describe('ProjectSettingsDialog', () => {
  beforeEach(() => { apiMock.mockReset(); vi.restoreAllMocks(); });

  it('saves metadata and transfers ownership', async () => {
    const saved = vi.fn(async () => {});
    render(<MantineProvider><ProjectSettingsDialog opened project={project} members={members} onClose={vi.fn()} onSaved={saved} onDeleted={vi.fn()} /></MantineProvider>);
    const dialog = await screen.findByRole('dialog', { name: 'Project settings' });
    fireEvent.change(within(dialog).getByRole('textbox', { name: /Name/ }), { target: { value: 'Control Plane 2' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save settings' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1', expect.objectContaining({ method: 'PATCH' })));
    fireEvent.change(within(dialog).getByLabelText('Project owner'), { target: { value: 'user-2' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Transfer ownership' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/owner/user-2', { method: 'PUT' }));
    expect(saved).toHaveBeenCalledTimes(2);
  });

  it('cancels, completes, and reports project deletion', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true);
    const deleted = vi.fn();
    render(<MantineProvider><ProjectSettingsDialog opened project={project} members={members} onClose={vi.fn()} onSaved={vi.fn(async () => {})} onDeleted={deleted} /></MantineProvider>);
    const button = within(await screen.findByRole('dialog', { name: 'Project settings' })).getByRole('button', { name: 'Delete project' });
    fireEvent.click(button);
    expect(apiMock).not.toHaveBeenCalled();
    apiMock.mockRejectedValueOnce(new Error('Delete denied'));
    fireEvent.click(button);
    expect(await screen.findByText('Delete denied')).toBeInTheDocument();
    apiMock.mockResolvedValueOnce(undefined as never);
    fireEvent.click(button);
    await waitFor(() => expect(deleted).toHaveBeenCalled());
    expect(confirm).toHaveBeenCalledTimes(3);
  });
});
