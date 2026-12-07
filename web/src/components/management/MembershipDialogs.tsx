import { ActionIcon, Alert, Button, Group, Modal, Select, Skeleton, Stack, Text } from '@mantine/core';
import { IconTrash } from '@tabler/icons-react';
import { useCallback, useEffect, useState } from 'react';
import { api } from '../../api';
import { useAsyncResource } from '../../hooks/useAsyncResource';
import type { Organization, Team, User } from '../../types';
import { AsyncError } from '../AsyncState';

function MemberDialog({ kind, resource, users, onClose }: { kind: 'organization' | 'team'; resource: Organization | Team | null; users: User[]; onClose(): void }) {
  const [userId, setUserId] = useState<string | null>(null);
  const [actionError, setActionError] = useState('');
  const basePath = kind === 'organization' ? '/admin/organizations' : '/admin/teams';
  const load = useCallback(async () => {
    return (await api<{ users: User[] }>(`${basePath}/${resource!.id}/members`)).users;
  }, [basePath, resource]);
  const { data, loading, error, reload } = useAsyncResource(load, `Unable to load ${kind} members`, Boolean(resource));
  useEffect(() => { setUserId(null); setActionError(''); }, [resource?.id]);
  const members = data ?? [];
  const available = users.filter((user) => !user.disabled && !members.some((member) => member.id === user.id));
  const change = async (method: 'PUT' | 'DELETE', memberID: string) => {
    setActionError('');
    try {
      await api(`${basePath}/${resource!.id}/members/${memberID}`, { method });
      setUserId(null);
      await reload();
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : `Unable to update ${kind} membership`);
    }
  };
  return <Modal opened={Boolean(resource)} onClose={onClose} title={`${kind === 'organization' ? 'Organization' : 'Team'} members · ${resource?.name ?? ''}`} centered>
    <Stack>
      {error && <AsyncError title="Members unavailable" detail={error} onRetry={() => void reload()} />}
      {actionError && <Alert color="red">{actionError}</Alert>}
      <Group align="end"><Select label={kind === 'organization' ? 'Add direct member' : 'Add team member'} searchable flex={1} data={available.map((user) => ({ value: user.id, label: `${user.displayName} · ${user.email}` }))} value={userId} onChange={setUserId} /><Button onClick={() => userId && void change('PUT', userId)} disabled={!userId}>Add</Button></Group>
      {loading && !data ? <Skeleton h={100} /> : members.map((member) => <Group key={member.id} justify="space-between"><div><Text fw={600}>{member.displayName}</Text><Text size="xs" c="dimmed">{member.email}</Text></div><ActionIcon color="red" variant="subtle" aria-label={`Remove ${member.displayName} from ${kind}`} onClick={() => void change('DELETE', member.id)}><IconTrash size={17} /></ActionIcon></Group>)}
      {!loading && members.length === 0 && <Text size="sm" c="dimmed" ta="center" py="md">No {kind === 'organization' ? 'direct ' : ''}members yet.</Text>}
    </Stack>
  </Modal>;
}

export function OrganizationMembersDialog(props: { organization: Organization | null; users: User[]; onClose(): void }) {
  return <MemberDialog kind="organization" resource={props.organization} users={props.users} onClose={props.onClose} />;
}

export function TeamMembersDialog(props: { team: Team | null; users: User[]; onClose(): void }) {
  return <MemberDialog kind="team" resource={props.team} users={props.users} onClose={props.onClose} />;
}
