import {
  ActionIcon,
  Alert,
  Badge,
  Breadcrumbs,
  Button,
  Card,
  Divider,
  Group,
  Modal,
  Select,
  SimpleGrid,
  Skeleton,
  Stack,
  Text,
  Textarea,
  TextInput,
  ThemeIcon,
  Title,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import {
  IconArrowLeft,
  IconArrowRight,
  IconBuilding,
  IconChevronRight,
  IconFolder,
  IconFolderPlus,
  IconPencil,
  IconPlus,
  IconSettings,
  IconTrash,
  IconUsers,
  IconUsersGroup,
} from '@tabler/icons-react';
import { useCallback, useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { api, jsonBody } from '../api';
import { useAuth } from '../auth';
import { apiCollection } from '../collections';
import { AsyncError } from '../components/AsyncState';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { Organization, OrganizationMembership, Project, Team, User } from '../types';
import { TeamMembersDialog } from '../components/management/MembershipDialogs';
import { ProjectMembersDialog } from '../components/management/ProjectMembersDialog';
import { DeleteResourceButton } from '../components/management/DeleteResourceButton';

interface WorkspaceData {
  organization: Organization;
  memberships: OrganizationMembership[];
  teams: Team[];
  projects: Project[];
}

function useOrganizationWorkspace() {
  const { organizationID = '' } = useParams();
  const load = useCallback(async (): Promise<WorkspaceData> => {
    const [organization, memberships, teams, projects] = await Promise.all([
      api<{ organization: Organization }>(`/organizations/${organizationID}`),
      api<{ memberships: OrganizationMembership[] }>(`/organizations/${organizationID}/memberships`),
      apiCollection<Team>(`/organizations/${organizationID}/teams`, 'teams'),
      apiCollection<Project>(`/organizations/${organizationID}/projects`, 'projects'),
    ]);
    return { organization: organization.organization, memberships: memberships.memberships, teams, projects };
  }, [organizationID]);
  const resource = useAsyncResource(load, 'Unable to load organization', Boolean(organizationID));
  return { organizationID, ...resource };
}

export function OrganizationsPage() {
  const { user } = useAuth();
  const [creating, setCreating] = useState(false);
  const load = useCallback(() => apiCollection<Organization>('/organizations', 'organizations'), []);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load organizations');
  const organizations = data ?? [];
  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <Group justify="space-between" align="end">
        <div><Badge variant="light" mb="sm">Workspaces</Badge><Title order={1}>Organizations</Title></div>
        {user?.role === 'admin' && <Button leftSection={<IconPlus size={17} />} onClick={() => setCreating(true)}>New organization</Button>}
      </Group>
      {error && <AsyncError title="Organizations unavailable" detail={error} onRetry={() => void reload()} />}
      {loading && !data ? <Skeleton h={260} radius="lg" /> : organizations.length === 0 && !error ? <Card withBorder radius="lg" p={50} ta="center"><ThemeIcon mx="auto" size={54} variant="light"><IconBuilding size={27} /></ThemeIcon><Title order={3} mt="md">No organizations available</Title><Text c="dimmed" mt="xs">Administrators can create the first organization and add members.</Text></Card> :
        <SimpleGrid cols={{ base: 1, sm: 2, lg: 3 }}>{organizations.map((organization) => (
          <Card key={organization.id} component={Link} to={`/organizations/${organization.id}`} withBorder radius="lg" p="xl" className="workspace-card">
            <Group justify="space-between"><ThemeIcon size={42} variant="light"><IconBuilding size={22} /></ThemeIcon><IconChevronRight size={19} /></Group>
            <Title order={3} mt="lg">{organization.name}</Title>
          </Card>
        ))}</SimpleGrid>}
      <OrganizationFormDialog opened={creating} onClose={() => setCreating(false)} onSaved={async () => { setCreating(false); await reload(); }} />
    </Stack>
  );
}

export function OrganizationOverviewPage() {
  const { user } = useAuth();
  const navigate = useNavigate();
  const { data, error, reload } = useOrganizationWorkspace();
  const [editing, setEditing] = useState(false);
  if (error) return <WorkspaceError detail={error} onRetry={() => void reload()} />;
  if (!data) return <WorkspaceSkeleton />;
  const cards = [
    { label: 'Members', value: data.memberships.length, icon: IconUsers, to: 'members' },
    { label: 'Teams', value: data.teams.length, icon: IconUsersGroup, to: `/teams?organization=${data.organization.id}` },
    { label: user?.role === 'admin' ? 'Projects' : 'Accessible projects', value: data.projects.length, icon: IconFolder, to: 'projects' },
  ];
  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <OrganizationHeader organization={data.organization} action={user?.role === 'admin' && <Group><Button variant="light" leftSection={<IconPencil size={16} />} onClick={() => setEditing(true)}>Edit organization</Button><DeleteResourceButton endpoint={`/admin/organizations/${data.organization.id}`} name={data.organization.name} kind="organization" onDeleted={() => navigate('/organizations')} /></Group>} />
      <SimpleGrid cols={{ base: 1, sm: 3 }}>{cards.map(({ label, value, icon: Icon, to }) => (
        <Card key={label} component={Link} to={to} withBorder radius="lg" p="xl" className="workspace-card">
          <Group justify="space-between"><ThemeIcon size={44} variant="light"><Icon size={23} /></ThemeIcon><IconChevronRight size={18} /></Group>
          <Text fz={34} fw={750} mt="lg">{value}</Text><Text fw={650}>{label}</Text>
        </Card>
      ))}</SimpleGrid>
      <SimpleGrid cols={{ base: 1, md: 2 }}>
        <Card withBorder radius="lg" p="xl"><Group justify="space-between" mb="md"><Title order={3}>Teams</Title><Button component={Link} to="members" variant="subtle" size="xs">Manage</Button></Group>{data.teams.slice(0, 4).map((team) => <Text key={team.id} py="xs" fw={600}>{team.name}</Text>)}{data.teams.length === 0 && <Text c="dimmed">No teams yet.</Text>}</Card>
        <Card withBorder radius="lg" p="xl"><Group justify="space-between" mb="md"><Title order={3}>Projects</Title><Button component={Link} to="projects" variant="subtle" size="xs">Open</Button></Group>{data.projects.slice(0, 4).map((project) => <Group key={project.id} py="xs" justify="space-between"><Text fw={600}>{project.name}</Text><Badge variant="light">{project.currentRole}</Badge></Group>)}{data.projects.length === 0 && <Text c="dimmed">No accessible projects yet.</Text>}</Card>
      </SimpleGrid>
      <OrganizationFormDialog opened={editing} organization={data.organization} onClose={() => setEditing(false)} onSaved={async () => { setEditing(false); await reload(); }} />
    </Stack>
  );
}

export function OrganizationMembershipPage() {
  const { user } = useAuth();
  const { organizationID, data, error, reload } = useOrganizationWorkspace();
  const [selectedUser, setSelectedUser] = useState<string | null>(null);
  const [memberError, setMemberError] = useState('');
  const [creatingTeam, setCreatingTeam] = useState(false);
  const [managedTeam, setManagedTeam] = useState<Team | null>(null);
  const loadUsers = useCallback(() => apiCollection<User>('/admin/users', 'users'), []);
  const userDirectory = useAsyncResource(loadUsers, 'Unable to load the user directory', user?.role === 'admin');
  const allUsers = userDirectory.data ?? [];
  if (error) return <WorkspaceError detail={error} onRetry={() => void reload()} />;
  if (!data) return <WorkspaceSkeleton />;
  const directIDs = new Set(data.memberships.filter((membership) => membership.direct).map((membership) => membership.user.id));
  const available = allUsers.filter((candidate) => !candidate.disabled && !directIDs.has(candidate.id));
  const addDirect = async () => {
    setMemberError('');
    try { await api(`/admin/organizations/${organizationID}/members/${selectedUser!}`, { method: 'PUT' }); setSelectedUser(null); await reload(); }
    catch (cause) { setMemberError(cause instanceof Error ? cause.message : 'Unable to add direct member'); }
  };
  const removeDirect = async (userID: string) => {
    setMemberError('');
    try { await api(`/admin/organizations/${organizationID}/members/${userID}`, { method: 'DELETE' }); await reload(); }
    catch (cause) { setMemberError(cause instanceof Error ? cause.message : 'Unable to remove direct member'); }
  };
  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <OrganizationHeader organization={data.organization} section="Members & teams" />
      {userDirectory.error && <AsyncError title="User directory unavailable" detail={userDirectory.error} onRetry={() => void userDirectory.reload()} />}
      {memberError && <Alert color="red">{memberError}</Alert>}
      {user?.role === 'admin' && <Card withBorder radius="lg" p="lg"><Group align="end"><Select label="Add direct organization member" searchable flex={1} data={available.map((candidate) => ({ value: candidate.id, label: `${candidate.displayName} · ${candidate.email}` }))} value={selectedUser} onChange={setSelectedUser} /><Button leftSection={<IconPlus size={16} />} disabled={!selectedUser} onClick={() => void addDirect()}>Add member</Button></Group></Card>}
      <Title order={2}>Membership</Title>
      <SimpleGrid cols={{ base: 1, md: 2 }}>{data.memberships.map((membership) => (
        <Card key={membership.user.id} withBorder radius="lg" p="lg"><Group justify="space-between" align="start"><div><Text fw={650}>{membership.user.displayName}</Text><Text size="sm" c="dimmed">{membership.user.email}</Text></div>{user?.role === 'admin' && membership.direct && <ActionIcon color="red" variant="subtle" aria-label={`Remove ${membership.user.displayName} from organization`} onClick={() => void removeDirect(membership.user.id)}><IconTrash size={17} /></ActionIcon>}</Group><Group mt="md" gap="xs">{membership.direct && <Badge variant="light">Direct member</Badge>}{membership.teams.map((team) => <Badge key={team.id} color="cyan" variant="light">Team · {team.name}</Badge>)}</Group></Card>
      ))}</SimpleGrid>
      {data.memberships.length === 0 && <Text c="dimmed">No organization members yet.</Text>}
      <Divider />
      <Group justify="space-between"><Title order={2}>Teams</Title>{user?.role === 'admin' && <Button leftSection={<IconPlus size={16} />} onClick={() => setCreatingTeam(true)}>New team</Button>}</Group>
      <SimpleGrid cols={{ base: 1, md: 2, lg: 3 }}>{data.teams.map((team) => <Card key={team.id} withBorder radius="lg" p="lg"><Group justify="space-between"><Text fw={650}>{team.name}</Text>{user?.role === 'admin' && <ActionIcon variant="light" aria-label={`Manage ${team.name} members`} onClick={() => setManagedTeam(team)}><IconSettings size={17} /></ActionIcon>}</Group></Card>)}</SimpleGrid>
      {data.teams.length === 0 && <Text c="dimmed">No teams yet.</Text>}
      <TeamFormDialog opened={creatingTeam} organizationID={organizationID} onClose={() => setCreatingTeam(false)} onSaved={async () => { setCreatingTeam(false); await reload(); }} />
      <TeamMembersDialog team={managedTeam} users={allUsers} onClose={() => { setManagedTeam(null); void reload(); }} />
    </Stack>
  );
}

export function OrganizationProjectsPage() {
  const { user } = useAuth();
  const { organizationID, data, error, reload } = useOrganizationWorkspace();
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<Project | null>(null);
  const [managing, setManaging] = useState<Project | null>(null);
  if (error) return <WorkspaceError detail={error} onRetry={() => void reload()} />;
  if (!data) return <WorkspaceSkeleton />;
  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <OrganizationHeader organization={data.organization} section="Projects" action={<Button leftSection={<IconFolderPlus size={17} />} onClick={() => setCreating(true)}>New project</Button>} />
      <SimpleGrid cols={{ base: 1, md: 2, lg: 3 }}>{data.projects.map((project) => {
        const canManage = user?.role === 'admin' || project.currentRole === 'owner';
        return <Card key={project.id} withBorder radius="lg" p="lg" className="project-card"><Group justify="space-between"><ThemeIcon variant="light"><IconFolder size={18} /></ThemeIcon><Badge variant="light">{project.currentRole}</Badge></Group><Title order={3} mt="lg">{project.name}</Title><Text size="sm" c="dimmed" mt="md" mih={42}>{project.description || 'No description yet.'}</Text><Divider my="md" /><Group justify="space-between"><Button component={Link} to={`/projects/${project.id}`} variant="light" size="xs" rightSection={<IconArrowRight size={14} />}>Open board</Button>{canManage && <Group gap="xs"><ActionIcon variant="subtle" aria-label={`Edit ${project.name}`} onClick={() => setEditing(project)}><IconPencil size={17} /></ActionIcon><ActionIcon variant="subtle" aria-label={`Manage ${project.name} access`} onClick={() => setManaging(project)}><IconSettings size={17} /></ActionIcon></Group>}</Group></Card>;
      })}</SimpleGrid>
      {data.projects.length === 0 && <Card withBorder radius="lg" p={45} ta="center"><Title order={3}>No projects here yet</Title><Text c="dimmed" mt="xs">Create the first project for {data.organization.name}.</Text></Card>}
      <ProjectFormDialog opened={creating} organizationID={organizationID} onClose={() => setCreating(false)} onSaved={async () => { setCreating(false); await reload(); }} />
      <ProjectFormDialog opened={Boolean(editing)} organizationID={organizationID} project={editing ?? undefined} onClose={() => setEditing(null)} onSaved={async () => { setEditing(null); await reload(); }} />
      <ProjectMembersDialog project={managing} onClose={() => setManaging(null)} />
    </Stack>
  );
}

function OrganizationHeader({ organization, section, action }: { organization: Organization; section?: string; action?: React.ReactNode }) {
  return <Stack gap="md"><Breadcrumbs separator={<IconChevronRight size={14} />}><Button component={Link} to="/organizations" variant="subtle" size="compact-sm" leftSection={<IconArrowLeft size={14} />}>Organizations</Button>{section ? <Button component={Link} to={`/organizations/${organization.id}`} variant="subtle" size="compact-sm">{organization.name}</Button> : <Text size="sm">{organization.name}</Text>}{section && <Text size="sm">{section}</Text>}</Breadcrumbs><Group justify="space-between" align="end"><Title order={1}>{organization.name}</Title>{action}</Group></Stack>;
}

function OrganizationFormDialog({ opened, organization, onClose, onSaved }: { opened: boolean; organization?: Organization; onClose(): void; onSaved(): Promise<void> }) {
  const [name, setName] = useState('');
  const [error, setError] = useState('');
  useEffect(() => { if (opened) { setName(organization?.name ?? ''); setError(''); } }, [opened, organization]);
  const save = async () => {
    setError('');
    try {
      await api(organization ? `/admin/organizations/${organization.id}` : '/admin/organizations', { method: organization ? 'PATCH' : 'POST', ...jsonBody({ name }) });
      notifications.show({ color: 'teal', message: organization ? 'Organization updated' : 'Organization created' });
      await onSaved();
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Unable to save organization'); }
  };
  return <Modal opened={opened} onClose={onClose} title={organization ? 'Edit organization' : 'Create organization'} centered><Stack>{error && <Alert color="red">{error}</Alert>}<TextInput label="Name" value={name} onChange={(event) => setName(event.currentTarget.value)} /><Button disabled={!name.trim()} onClick={() => void save()}>{organization ? 'Save organization' : 'Create organization'}</Button></Stack></Modal>;
}

function TeamFormDialog({ opened, organizationID, onClose, onSaved }: { opened: boolean; organizationID: string; onClose(): void; onSaved(): Promise<void> }) {
  const [name, setName] = useState('');
  const [error, setError] = useState('');
  const save = async () => {
    setError('');
    try { await api('/admin/teams', { method: 'POST', ...jsonBody({ organizationId: organizationID, name }) }); setName(''); await onSaved(); }
    catch (cause) { setError(cause instanceof Error ? cause.message : 'Unable to create team'); }
  };
  return <Modal opened={opened} onClose={onClose} title="Create team" centered><Stack>{error && <Alert color="red">{error}</Alert>}<TextInput label="Name" value={name} onChange={(event) => setName(event.currentTarget.value)} /><Button disabled={!name.trim()} onClick={() => void save()}>Create team</Button></Stack></Modal>;
}

function ProjectFormDialog({ opened, organizationID, project, onClose, onSaved }: { opened: boolean; organizationID: string; project?: Project; onClose(): void; onSaved(): Promise<void> }) {
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [error, setError] = useState('');
  useEffect(() => { if (opened) { setName(project?.name ?? ''); setDescription(project?.description ?? ''); setError(''); } }, [opened, project]);
  const save = async () => {
    setError('');
    try {
      const payload = project ? { name, description } : { organizationId: organizationID, name, description };
      await api(project ? `/projects/${project.id}` : '/projects', { method: project ? 'PATCH' : 'POST', ...jsonBody(payload) });
      notifications.show({ color: 'teal', message: project ? 'Project updated' : 'Project created' });
      await onSaved();
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Unable to save project'); }
  };
  return <Modal opened={opened} onClose={onClose} title={project ? 'Edit project' : 'Create project'} centered><Stack>{error && <Alert color="red">{error}</Alert>}<TextInput label="Name" value={name} onChange={(event) => setName(event.currentTarget.value)} /><Textarea label="Description" minRows={3} value={description} onChange={(event) => setDescription(event.currentTarget.value)} /><Button disabled={!name.trim()} onClick={() => void save()}>{project ? 'Save project' : 'Create project'}</Button></Stack></Modal>;
}

function WorkspaceSkeleton() {
  return <Stack maw={1180} mx="auto"><Skeleton h={42} w="42%" /><SimpleGrid cols={{ base: 1, sm: 3 }}>{[1, 2, 3].map((value) => <Skeleton key={value} h={180} radius="lg" />)}</SimpleGrid></Stack>;
}

function WorkspaceError({ detail, onRetry }: { detail: string; onRetry(): void }) {
  return <Stack maw={800} mx="auto"><AsyncError title="Organization unavailable" detail={detail} onRetry={onRetry} /><Button component={Link} to="/organizations" variant="light">Back to organizations</Button></Stack>;
}
