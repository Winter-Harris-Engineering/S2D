import { Alert, Badge, Button, Card, Group, Modal, Select, SimpleGrid, Skeleton, Stack, Text, TextInput, ThemeIcon, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconPlus, IconSettings, IconUsersGroup } from '@tabler/icons-react';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { api, jsonBody } from '../api';
import { useAuth } from '../auth';
import { apiCollection } from '../collections';
import { AsyncError } from '../components/AsyncState';
import { TeamMembersDialog } from '../components/management/MembershipDialogs';
import { DeleteResourceButton } from '../components/management/DeleteResourceButton';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { Organization, Team, User } from '../types';

export function TeamsPage() {
  const { user } = useAuth();
  const [searchParams, setSearchParams] = useSearchParams();
  const [creating, setCreating] = useState(false);
  const [managedTeam, setManagedTeam] = useState<Team | null>(null);
  const load = useCallback(async () => {
    const [teams, organizations, users] = await Promise.all([
      apiCollection<Team>('/teams', 'teams'),
      apiCollection<Organization>('/organizations', 'organizations'),
      user?.role === 'admin' ? apiCollection<User>('/admin/users', 'users') : Promise.resolve([]),
    ]);
    return { teams, organizations, users };
  }, [user?.role]);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load teams');
  const organizationID = searchParams.get('organization') ?? '';
  const teams = useMemo(() => (data?.teams ?? []).filter((team) => !organizationID || team.organizationId === organizationID), [data?.teams, organizationID]);
  const organizations = data?.organizations ?? [];

  return <Stack gap="xl" maw={1180} mx="auto">
    <Group justify="space-between" align="end">
      <div><Badge variant="light" mb="sm">Collaboration</Badge><Title order={1}>Teams</Title></div>
      {user?.role === 'admin' && <Button leftSection={<IconPlus size={17} />} disabled={organizations.length === 0} onClick={() => setCreating(true)}>New team</Button>}
    </Group>
    {error && <AsyncError title="Teams unavailable" detail={error} onRetry={() => void reload()} />}
    <Select label="Organization" placeholder="All organizations" clearable w="100%" maw={320} data={organizations.map((organization) => ({ value: organization.id, label: organization.name }))} value={organizationID || null} onChange={(value) => setSearchParams(value ? { organization: value } : {})} />
    {loading && !data ? <Skeleton h={260} radius="lg" /> : teams.length === 0 && !error ? <Card withBorder radius="lg" p={50} ta="center"><ThemeIcon mx="auto" size={54} variant="light"><IconUsersGroup size={27} /></ThemeIcon><Title order={3} mt="md">No teams available</Title><Text c="dimmed" mt="xs">Administrators can create a team in an organization and add users to it.</Text></Card> :
      <SimpleGrid cols={{ base: 1, sm: 2, lg: 3 }}>{teams.map((team) => <Card key={team.id} withBorder radius="lg" p="xl">
        <Group justify="space-between" align="start"><ThemeIcon size={42} variant="light"><IconUsersGroup size={22} /></ThemeIcon>{user?.role === 'admin' && <Group gap="xs"><Button size="xs" variant="light" leftSection={<IconSettings size={15} />} onClick={() => setManagedTeam(team)}>Members</Button><DeleteResourceButton endpoint={`/admin/teams/${team.id}`} name={team.name} kind="team" compact onDeleted={reload} /></Group>}</Group>
        <Title order={3} mt="lg">{team.name}</Title><Text size="sm" c="dimmed" mt={4}>{organizations.find((organization) => organization.id === team.organizationId)?.name}</Text>
      </Card>)}</SimpleGrid>}
    <CreateTeamDialog opened={creating} organizations={organizations} initialOrganizationID={organizationID} onClose={() => setCreating(false)} onCreated={async () => { setCreating(false); await reload(); }} />
    <TeamMembersDialog team={managedTeam} users={data?.users ?? []} onClose={() => setManagedTeam(null)} />
  </Stack>;
}

function CreateTeamDialog({ opened, organizations, initialOrganizationID, onClose, onCreated }: { opened: boolean; organizations: Organization[]; initialOrganizationID: string; onClose(): void; onCreated(): Promise<void> }) {
  const [organizationID, setOrganizationID] = useState<string | null>(null);
  const [name, setName] = useState('');
  const [error, setError] = useState('');
  const defaultOrganizationID = organizations.some((organization) => organization.id === initialOrganizationID) ? initialOrganizationID : organizations[0]?.id || null;
  const selectedOrganizationID = organizationID || defaultOrganizationID;
  useEffect(() => { if (opened) { setOrganizationID(defaultOrganizationID); setName(''); setError(''); } }, [defaultOrganizationID, opened]);
  const create = async () => {
    setError('');
    try {
      await api('/admin/teams', { method: 'POST', ...jsonBody({ organizationId: selectedOrganizationID!, name }) });
      notifications.show({ color: 'teal', message: 'Team created' });
      await onCreated();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to create team');
    }
  };
  return <Modal opened={opened} onClose={onClose} title="Create team" centered><Stack>{error && <Alert color="red">{error}</Alert>}<Select label="Organization" required data={organizations.map((organization) => ({ value: organization.id, label: organization.name }))} value={selectedOrganizationID} onChange={setOrganizationID} /><TextInput label="Name" required value={name} onChange={(event) => setName(event.currentTarget.value)} /><Button disabled={!selectedOrganizationID || !name.trim()} onClick={() => void create()}>Create team</Button></Stack></Modal>;
}
