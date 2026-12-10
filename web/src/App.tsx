import { Center, Loader } from '@mantine/core';
import { lazy, Suspense } from 'react';
import { Navigate, Route, Routes, useLocation } from 'react-router-dom';
import { useAuth } from './auth';
import { ApplicationShell } from './components/ApplicationShell';
import { LoginPage, SetupPage } from './pages/AuthPages';

const DashboardPage = lazy(() => import('./pages/DashboardPage').then((module) => ({ default: module.DashboardPage })));
const DevicePage = lazy(() => import('./pages/DevicePage').then((module) => ({ default: module.DevicePage })));
const ProjectsPage = lazy(() => import('./pages/ProjectsPage').then((module) => ({ default: module.ProjectsPage })));
const ProjectPlannerPage = lazy(() => import('./pages/ProjectPlannerPage').then((module) => ({ default: module.ProjectPlannerPage })));
const OrganizationsPage = lazy(() => import('./pages/OrganizationsPage').then((module) => ({ default: module.OrganizationsPage })));
const OrganizationOverviewPage = lazy(() => import('./pages/OrganizationsPage').then((module) => ({ default: module.OrganizationOverviewPage })));
const OrganizationMembershipPage = lazy(() => import('./pages/OrganizationsPage').then((module) => ({ default: module.OrganizationMembershipPage })));
const OrganizationProjectsPage = lazy(() => import('./pages/OrganizationsPage').then((module) => ({ default: module.OrganizationProjectsPage })));
const AdminPage = lazy(() => import('./pages/AdminPage').then((module) => ({ default: module.AdminPage })));
const SSOConfigurationPage = lazy(() => import('./pages/SSOConfigurationPage').then((module) => ({ default: module.SSOConfigurationPage })));
const AccountPage = lazy(() => import('./pages/AccountPage').then((module) => ({ default: module.AccountPage })));
const TeamsPage = lazy(() => import('./pages/TeamsPage').then((module) => ({ default: module.TeamsPage })));

export default function App() {
  const auth = useAuth();
  const location = useLocation();
  if (auth.setupRequired) return <SetupPage />;
  // Keep the hash, so a comment's link returns to the comment after sign-in.
  if (!auth.user) return <LoginPage returnTo={location.pathname + location.search + location.hash} />;

  return (
    <ApplicationShell>
      <Suspense fallback={<Center mih="60vh"><Loader /></Center>}>
        <Routes>
          <Route path="/" element={<DashboardPage />} />
          <Route path="/organizations" element={<OrganizationsPage />} />
          <Route path="/organizations/:organizationID" element={<OrganizationOverviewPage />} />
          <Route path="/organizations/:organizationID/members" element={<OrganizationMembershipPage />} />
          <Route path="/organizations/:organizationID/projects" element={<OrganizationProjectsPage />} />
          <Route path="/projects" element={<ProjectsPage />} />
          <Route path="/teams" element={<TeamsPage />} />
          <Route path="/projects/:projectID" element={<ProjectPlannerPage />} />
          <Route path="/projects/:projectID/issues/:issueNumber" element={<ProjectPlannerPage />} />
          <Route path="/device" element={<DevicePage />} />
          <Route path="/account" element={<AccountPage />} />
          <Route path="/admin" element={auth.user.role === 'admin' ? <AdminPage /> : <Navigate to="/" replace />} />
          <Route path="/admin/sso" element={auth.user.role === 'admin' ? <SSOConfigurationPage /> : <Navigate to="/" replace />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </Suspense>
    </ApplicationShell>
  );
}
