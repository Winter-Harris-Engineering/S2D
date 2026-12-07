import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../../api';
import type { ProjectLabel, ProjectMilestone } from '../../extendedTypes';
import { PlanningFieldsDialog } from './PlanningFieldsDialog';

vi.mock('../../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return { ...actual, ColorInput: ({ label, value, onChange }: { label?: string; value: string; onChange(value: string): void }) => <label>{label}<input aria-label={label} value={value} onChange={(event) => onChange(event.currentTarget.value)} /></label> };
});

const apiMock = vi.mocked(api);
const label: ProjectLabel = { id: 'label-1', projectId: 'project-1', name: 'backend', color: '#7950f2', createdAt: '2026-01-01T00:00:00Z' };
const milestone: ProjectMilestone = { id: 'milestone-1', projectId: 'project-1', title: 'Beta', description: 'First release', dueAt: '2026-10-01T12:00:00Z', closed: false, openCount: 1, doneCount: 0, createdAt: '2026-01-01T00:00:00Z' };

describe('PlanningFieldsDialog', () => {
  beforeEach(() => { apiMock.mockReset(); });

  it('creates and removes labels and creates, closes, and removes milestones', async () => {
    const changed = vi.fn(async () => {});
    render(<MantineProvider><PlanningFieldsDialog opened projectID="project-1" labels={[label]} milestones={[milestone]} onClose={vi.fn()} onChanged={changed} /></MantineProvider>);
    const dialog = await screen.findByRole('dialog', { name: 'Planning fields' });
    fireEvent.change(within(dialog).getByLabelText('Label name'), { target: { value: 'frontend' } });
    fireEvent.change(within(dialog).getByLabelText('Color'), { target: { value: '#228be6' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add label' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/labels', expect.objectContaining({ method: 'POST' })));
    fireEvent.click(within(dialog).getByLabelText('Delete backend label'));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/labels/label-1', { method: 'DELETE' }));

    fireEvent.change(within(dialog).getByLabelText('Milestone title'), { target: { value: 'General availability' } });
    fireEvent.change(within(dialog).getByLabelText('Description'), { target: { value: 'Production release' } });
    fireEvent.change(within(dialog).getByLabelText('Due date'), { target: { value: '2026-11-01' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add milestone' }));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/milestones', expect.objectContaining({ method: 'POST', body: expect.stringContaining('2026-11-01') })));
    fireEvent.click(within(dialog).getByLabelText('Close Beta milestone'));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/milestones/milestone-1', expect.objectContaining({ method: 'PATCH' })));
    fireEvent.click(within(dialog).getByLabelText('Delete Beta milestone'));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/projects/project-1/milestones/milestone-1', { method: 'DELETE' }));
    expect(changed).toHaveBeenCalledTimes(5);
  });

  it('renders empty collections and reports a mutation failure', async () => {
    apiMock.mockRejectedValue(new Error('Field denied'));
    render(<MantineProvider><PlanningFieldsDialog opened projectID="project-1" labels={[]} milestones={[]} onClose={vi.fn()} onChanged={vi.fn(async () => {})} /></MantineProvider>);
    const dialog = await screen.findByRole('dialog', { name: 'Planning fields' });
    expect(within(dialog).getByText('No labels yet.')).toBeInTheDocument();
    expect(within(dialog).getByText('No milestones yet.')).toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText('Label name'), { target: { value: 'blocked' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add label' }));
    expect(await within(dialog).findByText('Field denied')).toBeInTheDocument();
  });
});
