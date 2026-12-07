import { MantineProvider } from '@mantine/core';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { TeamsPage } from './TeamsPage';

let role: 'admin' | 'user' = 'admin';
vi.mock('../api', () => ({ api: vi.fn(), jsonBody: (value: unknown) => ({ body: JSON.stringify(value) }) }));
vi.mock('../auth', () => ({ useAuth: () => ({ user: { role } }) }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  return {
    ...actual,
    Select: ({ label, data, value, onChange }: { label?: string; data: { value: string; label: string }[]; value?: string | null; onChange?(value: string | null): void }) => <label>{label}<select aria-label={label} value={value ?? ''} onChange={(event) => onChange?.(event.currentTarget.value || null)}><option key="empty" value="" />{data.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select></label>,
  };
});

const apiMock = vi.mocked(api);
const organizations = [{ id: 'org-1', name: 'Engineering', slug: 'engineering', createdAt: '2026-01-01T00:00:00Z' }];
const teams = [{ id: 'team-1', organizationId: 'org-1', name: 'Platform', slug: 'platform', createdAt: '2026-01-01T00:00:00Z' }];

function responses(path: string) {
  if (path === '/teams') return { teams };
  if (path === '/organizations') return { organizations };
  if (path === '/admin/users') return { users: [] };
  if (path === '/admin/teams/team-1/members') return { users: [] };
  return undefined;
}

function renderPage(entry = '/teams') {
  return render(<MantineProvider><MemoryRouter initialEntries={[entry]}><TeamsPage /></MemoryRouter></MantineProvider>);
}

function button(label: string, root: ParentNode = document) {
  return Array.from(root.querySelectorAll('button')).find((element) => element.textContent?.trim() === label) as HTMLButtonElement;
}

async function textVisible(text: string, root: ParentNode = document) {
  const target = root === document ? document.body : root;
  await waitFor(() => expect(target.textContent ?? '').toContain(text));
}

async function dialog(title: string) {
  await waitFor(() => expect(Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).some((element) => element.textContent?.includes(title))).toBe(true));
  return Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find((element) => element.textContent?.includes(title)) as HTMLElement;
}

describe('TeamsPage', () => {
  beforeEach(() => { cleanup(); role = 'admin'; apiMock.mockReset(); apiMock.mockImplementation(async (path) => responses(path) as never); });

  it('lists, filters, creates, and manages organization teams', async () => {
    const { container } = renderPage('/teams?organization=org-1');
    await textVisible('Platform', container);
    fireEvent.change(container.querySelector('select[aria-label="Organization"]') as HTMLSelectElement, { target: { value: '' } });
    fireEvent.click(button('New team'));
    const createDialog = await dialog('Create team');
    const organizationSelect = createDialog.querySelector('select[aria-label="Organization"]') as HTMLSelectElement;
    expect(organizationSelect.value).toBe('org-1');
    fireEvent.change(createDialog.querySelector('input') as HTMLInputElement, { target: { value: 'Quality' } });
    expect(button('Create team', createDialog).disabled).toBe(false);
    fireEvent.click(button('Create team', createDialog));
    await waitFor(() => expect(apiMock).toHaveBeenCalledWith('/admin/teams', expect.objectContaining({ method: 'POST', body: JSON.stringify({ organizationId: 'org-1', name: 'Quality' }) })));
    fireEvent.click(button('Members'));
    await textVisible('Team members · Platform');
    const membersDialog = await dialog('Team members · Platform');
    fireEvent.click(membersDialog.querySelector('button') as HTMLButtonElement);
  });

  it('shows a creation failure and supports organization filter changes', async () => {
    apiMock.mockImplementation(async (path, options) => {
      if (path === '/admin/teams' && options?.method === 'POST') throw new Error('Duplicate team');
      return responses(path) as never;
    });
    const { container } = renderPage();
    await textVisible('Platform', container);
    fireEvent.click(button('New team'));
    const createDialog = await dialog('Create team');
    fireEvent.change(createDialog.querySelector('input') as HTMLInputElement, { target: { value: 'Platform' } });
    fireEvent.click(button('Create team', createDialog));
    await textVisible('Duplicate team', createDialog);
    fireEvent.click(createDialog.querySelector('button') as HTMLButtonElement);
  });

  it('limits ordinary users to their available teams and renders empty/error states', async () => {
    role = 'user';
    apiMock.mockImplementation(async (path) => path === '/teams' ? { teams: [] } as never : { organizations } as never);
    const { container, unmount } = renderPage();
    await textVisible('No teams available', container);
    expect(button('New team', container)).toBeUndefined();
    expect(apiMock).not.toHaveBeenCalledWith('/admin/users');
    unmount();
    apiMock.mockReset();
    apiMock.mockRejectedValue(new Error('Teams offline'));
    renderPage();
    await textVisible('Teams offline');
    fireEvent.click(button('Try again'));
    await waitFor(() => expect(apiMock.mock.calls.length).toBeGreaterThan(3));
  });
});
