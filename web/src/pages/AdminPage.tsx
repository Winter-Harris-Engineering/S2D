import {
  ActionIcon, Alert, Badge, Button, Card, Group, Modal, PasswordInput, Select,
  SimpleGrid, Skeleton, Stack, Switch, Table, Tabs, Text, TextInput, Title,
} from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconBuilding, IconPlus, IconSettings, IconShield, IconUsers, IconUsersGroup } from '@tabler/icons-react';
import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, jsonBody } from '../api';
import { AsyncError } from '../components/AsyncState';
import { apiCollection } from '../collections';
import { AuditPanel, ResetPasswordDialog } from '../components/management/AdminSecurityPanels';
import { UpdatesPanel, type UpdateStatus } from '../components/management/UpdatesPanel';
import { DeleteUserDialog } from '../components/management/DeleteUserDialog';
import { OrganizationMembersDialog, TeamMembersDialog } from '../components/management/MembershipDialogs';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { Organization, Role, Team, User } from '../types';

interface AdminData {
  users: User[];
  organizations: Organization[];
  teams: Team[];
}

export function AdminPage() {
  const [dialog, setDialog] = useState<'user' | 'organization' | 'team' | null>(null);
  const [managedOrganization, setManagedOrganization] = useState<Organization | null>(null);
  const [managedTeam, setManagedTeam] = useState<Team | null>(null);
  const [resettingUser, setResettingUser] = useState<User | null>(null);
  const [deletingUser, setDeletingUser] = useState<User | null>(null);
  const [updates, setUpdates] = useState<UpdateStatus | null>(null);
  const [updatesError, setUpdatesError] = useState('');
  const refreshUpdates = useCallback(async () => {
    try {
      const result = await api<UpdateStatus>('/admin/updates');
      setUpdates(result?.repository ? result : null);
      setUpdatesError(result?.repository ? '' : 'Update status is unavailable');
    } catch (cause) {
      setUpdates(null);
      setUpdatesError(cause instanceof Error ? cause.message : 'Update status is unavailable');
    }
  }, []);
  useEffect(() => {
    void refreshUpdates();
    const timer = window.setInterval(() => void refreshUpdates(), 30000);
    return () => window.clearInterval(timer);
  }, [refreshUpdates]);
  const load = useCallback(async (): Promise<AdminData> => {
    const [users, organizations, teams] = await Promise.all([
      apiCollection<User>('/admin/users', 'users'),
      apiCollection<Organization>('/organizations', 'organizations'),
      apiCollection<Team>('/teams', 'teams'),
    ]);
    return { users, organizations, teams };
  }, []);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load administration');
  const users = data?.users ?? [];
  const organizations = data?.organizations ?? [];
  const teams = data?.teams ?? [];

  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <div>
        <Group justify="space-between"><Group gap="sm"><IconShield size={28} /><Title order={1}>Administration</Title></Group><Button component={Link} to="/admin/sso" variant="default">SSO Configuration</Button></Group>
      </div>
      <SimpleGrid cols={{ base: 1, sm: 3 }}>
        <Summary label="Users" value={loading ? undefined : users.length} icon={<IconUsers />} />
        <Summary label="Organizations" value={loading ? undefined : organizations.length} icon={<IconBuilding />} />
        <Summary label="Teams" value={loading ? undefined : teams.length} icon={<IconUsersGroup />} />
      </SimpleGrid>
      {error && <AsyncError title="Administration unavailable" detail={error} onRetry={() => void reload()} />}
      <Card withBorder radius="lg" p="lg">
        {loading && !data ? <Skeleton h={300} radius="md" /> : (
          <Tabs defaultValue="users">
            <Tabs.List>
              <Tabs.Tab value="users">Users</Tabs.Tab>
              <Tabs.Tab value="organizations">Organizations</Tabs.Tab>
              <Tabs.Tab value="teams">Teams</Tabs.Tab>
              <Tabs.Tab value="audit">Audit log</Tabs.Tab>
              <Tabs.Tab value="updates"><Group gap={6}>Updates{updates?.updateAvailable && <span aria-label="Update available" style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--mantine-color-blue-6)' }} />}</Group></Tabs.Tab>
            </Tabs.List>
            <Tabs.Panel value="users" pt="lg">
              <Group justify="space-between" mb="md"><Title order={3}>User accounts</Title><Button size="xs" leftSection={<IconPlus size={15} />} onClick={() => setDialog('user')}>Create user</Button></Group>
              <Table.ScrollContainer minWidth={760}>
                <Table striped highlightOnHover>
                  <Table.Thead><Table.Tr><Table.Th>User</Table.Th><Table.Th>Role</Table.Th><Table.Th>Status</Table.Th><Table.Th>Created</Table.Th><Table.Th /></Table.Tr></Table.Thead>
                  <Table.Tbody>{users.map((user) => <UserRow key={user.id} user={user} reload={reload} onReset={() => setResettingUser(user)} onDelete={() => setDeletingUser(user)} />)}</Table.Tbody>
                </Table>
              </Table.ScrollContainer>
            </Tabs.Panel>
            <Tabs.Panel value="organizations" pt="lg">
              <Group justify="space-between" mb="md"><Title order={3}>Organizations</Title><Button size="xs" leftSection={<IconPlus size={15} />} onClick={() => setDialog('organization')}>Create organization</Button></Group>
              <SimpleGrid cols={{ base: 1, sm: 2 }}>{organizations.map((organization) => <Card key={organization.id} withBorder><Group justify="space-between"><Text fw={650}>{organization.name}</Text><ActionIcon variant="subtle" aria-label={`Manage ${organization.name} members`} onClick={() => setManagedOrganization(organization)}><IconSettings size={18} /></ActionIcon></Group></Card>)}</SimpleGrid>
              {organizations.length === 0 && <Text c="dimmed">No organizations yet.</Text>}
            </Tabs.Panel>
            <Tabs.Panel value="teams" pt="lg">
              <Group justify="space-between" mb="md"><Title order={3}>Teams</Title><Button size="xs" leftSection={<IconPlus size={15} />} onClick={() => setDialog('team')} disabled={organizations.length === 0}>Create team</Button></Group>
              <SimpleGrid cols={{ base: 1, sm: 2 }}>{teams.map((team) => <Card key={team.id} withBorder><Group justify="space-between"><div><Text fw={650}>{team.name}</Text><Text size="xs" c="dimmed">{organizations.find((organization) => organization.id === team.organizationId)?.name}</Text></div><ActionIcon variant="subtle" aria-label={`Manage ${team.name} members`} onClick={() => setManagedTeam(team)}><IconSettings size={18} /></ActionIcon></Group></Card>)}</SimpleGrid>
              {teams.length === 0 && <Text c="dimmed">No teams yet.</Text>}
            </Tabs.Panel>
            <Tabs.Panel value="audit" pt="lg"><AuditPanel /></Tabs.Panel>
            <Tabs.Panel value="updates" pt="lg"><UpdatesPanel status={updates} loadError={updatesError} refresh={refreshUpdates} /></Tabs.Panel>
          </Tabs>
        )}
      </Card>
      <CreateDialog type={dialog} organizations={organizations} onClose={() => setDialog(null)} onCreated={async () => { setDialog(null); await reload(); }} />
      <ResetPasswordDialog user={resettingUser} onClose={() => setResettingUser(null)} />
      {deletingUser && <DeleteUserDialog key={deletingUser.id} user={deletingUser} onClose={() => setDeletingUser(null)} onDeleted={async () => { setDeletingUser(null); await reload(); }} />}
      <OrganizationMembersDialog organization={managedOrganization} users={users} onClose={() => setManagedOrganization(null)} />
      <TeamMembersDialog team={managedTeam} users={users} onClose={() => setManagedTeam(null)} />
    </Stack>
  );
}

function Summary({ label, value, icon }: { label: string; value?: number; icon: React.ReactNode }) {
  return <Card withBorder radius="lg" p="lg"><Group justify="space-between"><div><Text size="xs" tt="uppercase" fw={700} c="dimmed">{label}</Text><Text fz={28} fw={750}>{value ?? '—'}</Text></div>{icon}</Group></Card>;
}

function UserRow({ user, reload, onReset, onDelete }: { user: User; reload(): Promise<void>; onReset(): void; onDelete(): void }) {
  const [role, setRole] = useState<Role>(user.role);
  const [disabled, setDisabled] = useState(user.disabled);
  const save = async (nextRole = role, nextDisabled = disabled) => {
    try {
      await api(`/admin/users/${user.id}`, { method: 'PATCH', ...jsonBody({ role: nextRole, disabled: nextDisabled }) });
      await reload();
      notifications.show({ color: 'teal', message: `${user.displayName} updated` });
    } catch (cause) {
      notifications.show({ color: 'red', message: cause instanceof Error ? cause.message : 'Unable to update user' });
    }
  };
  return <Table.Tr><Table.Td><Text fw={600}>{user.displayName}</Text><Text size="xs" c="dimmed">{user.email}</Text></Table.Td><Table.Td><Select size="xs" w={110} data={[{ value: 'user', label: 'User' }, { value: 'admin', label: 'Admin' }]} value={role} onChange={(value) => { const next = value as Role; setRole(next); void save(next, disabled); }} /></Table.Td><Table.Td><Badge color={user.disabled ? 'gray' : 'teal'} variant="light">{user.disabled ? 'Disabled' : 'Active'}</Badge></Table.Td><Table.Td><Text size="sm">{new Date(user.createdAt).toLocaleDateString()}</Text></Table.Td><Table.Td><Group gap="xs" wrap="nowrap"><Button size="compact-xs" variant="subtle" onClick={onReset}>Reset password</Button><Switch aria-label={`Toggle ${user.displayName}`} checked={!disabled} onChange={(event) => { const next = !event.currentTarget.checked; setDisabled(next); void save(role, next); }} /><Button size="compact-xs" variant="subtle" color="red.6" onClick={onDelete}>Delete user</Button></Group></Table.Td></Table.Tr>;
}

function CreateDialog({ type, organizations, onClose, onCreated }: { type: 'user' | 'organization' | 'team' | null; organizations: Organization[]; onClose(): void; onCreated(): Promise<void> }) {
  const [values, setValues] = useState({ displayName: '', email: '', password: '', role: 'user', name: '', organizationId: '' });
  const [error, setError] = useState('');
  const submit = async () => {
    setError('');
    try {
      if (type === 'user') await api('/admin/users', { method: 'POST', ...jsonBody({ displayName: values.displayName, email: values.email, password: values.password, role: values.role }) });
      if (type === 'organization') await api('/admin/organizations', { method: 'POST', ...jsonBody({ name: values.name }) });
      if (type === 'team') await api('/admin/teams', { method: 'POST', ...jsonBody({ organizationId: values.organizationId, name: values.name }) });
      setValues({ displayName: '', email: '', password: '', role: 'user', name: '', organizationId: '' });
      await onCreated();
      notifications.show({ color: 'teal', message: 'Created successfully' });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Creation failed');
    }
  };
  return <Modal opened={type !== null} onClose={onClose} title={`Create ${type ?? ''}`} centered><Stack>{error && <Alert color="red">{error}</Alert>}{type === 'user' ? <><TextInput label="Display name" value={values.displayName} onChange={(event) => setValues({ ...values, displayName: event.currentTarget.value })} /><TextInput label="Email" value={values.email} onChange={(event) => setValues({ ...values, email: event.currentTarget.value })} /><PasswordInput label="Initial password" description="At least 12 characters" value={values.password} onChange={(event) => setValues({ ...values, password: event.currentTarget.value })} /><Select label="Role" data={[{ value: 'user', label: 'User' }, { value: 'admin', label: 'Administrator' }]} value={values.role} onChange={(value) => setValues({ ...values, role: value ?? 'user' })} /></> : <>{type === 'team' && <Select label="Organization" data={organizations.map((organization) => ({ value: organization.id, label: organization.name }))} value={values.organizationId || null} onChange={(value) => setValues({ ...values, organizationId: value ?? '' })} />}<TextInput label="Name" value={values.name} onChange={(event) => setValues({ ...values, name: event.currentTarget.value })} /></>}<Button onClick={() => void submit()}>Create</Button></Stack></Modal>;
}
