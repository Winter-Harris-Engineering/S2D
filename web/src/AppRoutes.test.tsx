import { MantineProvider } from '@mantine/core';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';

let role: 'admin' | 'user' = 'admin';
vi.mock('./auth', () => ({ useAuth: () => ({ setupRequired: false, user: { role } }) }));
vi.mock('./components/ApplicationShell', () => ({ ApplicationShell: ({ children }: { children: React.ReactNode }) => <main>{children}</main> }));
vi.mock('./pages/DashboardPage', () => ({ DashboardPage: () => <div>Dashboard route</div> }));
vi.mock('./pages/DevicePage', () => ({ DevicePage: () => <div>Device route</div> }));
vi.mock('./pages/ProjectsPage', () => ({ ProjectsPage: () => <div>Projects route</div> }));
vi.mock('./pages/ProjectPlannerPage', () => ({ ProjectPlannerPage: () => <div>Planner route</div> }));
vi.mock('./pages/OrganizationsPage', () => ({
  OrganizationsPage: () => <div>Organizations route</div>,
  OrganizationOverviewPage: () => <div>Organization overview route</div>,
  OrganizationMembershipPage: () => <div>Organization members route</div>,
  OrganizationProjectsPage: () => <div>Organization projects route</div>,
}));
vi.mock('./pages/AdminPage', () => ({ AdminPage: () => <div>Admin route</div> }));
vi.mock('./pages/SSOConfigurationPage', () => ({ SSOConfigurationPage: () => <div>SSO configuration route</div> }));
vi.mock('./pages/AccountPage', () => ({ AccountPage: () => <div>Account route</div> }));
vi.mock('./pages/TeamsPage', () => ({ TeamsPage: () => <div>Teams route</div> }));

const routes = [
  ['/', 'Dashboard route'],
  ['/organizations', 'Organizations route'],
  ['/organizations/org-1', 'Organization overview route'],
  ['/organizations/org-1/members', 'Organization members route'],
  ['/organizations/org-1/projects', 'Organization projects route'],
  ['/projects', 'Projects route'],
  ['/teams', 'Teams route'],
  ['/projects/project-1', 'Planner route'],
  ['/projects/project-1/issues/1', 'Planner route'],
  ['/device', 'Device route'],
  ['/account', 'Account route'],
  ['/admin', 'Admin route'],
  ['/admin/sso', 'SSO configuration route'],
] as const;

describe('authenticated application routes', () => {
  beforeEach(() => { role = 'admin'; });
  for (const [path, marker] of routes) {
    it(`loads ${path}`, async () => {
      render(<MantineProvider><MemoryRouter initialEntries={[path]}><App /></MemoryRouter></MantineProvider>);
      expect(await screen.findByText(marker)).toBeInTheDocument();
    });
  }

  it('protects administration and redirects unknown paths', async () => {
    role = 'user';
    const denied = render(<MantineProvider><MemoryRouter initialEntries={['/admin']}><App /></MemoryRouter></MantineProvider>);
    expect(await screen.findByText('Dashboard route')).toBeInTheDocument();
    denied.unmount();
    role = 'admin';
    render(<MantineProvider><MemoryRouter initialEntries={['/missing']}><App /></MemoryRouter></MantineProvider>);
    expect(await screen.findByText('Dashboard route')).toBeInTheDocument();
  });

  it('denies ordinary users direct access to SSO configuration', async () => {
    role = 'user';
    render(<MantineProvider><MemoryRouter initialEntries={['/admin/sso']}><App /></MemoryRouter></MantineProvider>);
    expect(await screen.findByText('Dashboard route')).toBeInTheDocument();
    expect(screen.queryByText('SSO configuration route')).not.toBeInTheDocument();
  });
});
