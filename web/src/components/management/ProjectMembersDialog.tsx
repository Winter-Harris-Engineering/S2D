import { ActionIcon, Alert, Badge, Button, Divider, Grid, Group, Modal, Select, Skeleton, Stack, Text, Title } from '@mantine/core';
import { IconTrash, IconUserPlus, IconUsersGroup } from '@tabler/icons-react';
import { useCallback, useEffect, useState } from 'react';
import { api, jsonBody } from '../../api';
import { apiCollection } from '../../collections';
import { useAsyncResource } from '../../hooks/useAsyncResource';
import type { Project, ProjectMember, ProjectRole, ProjectTeamAccess, Team, User } from '../../types';
import { AsyncError } from '../AsyncState';

export function ProjectMembersDialog({ project, onClose }: { project: Project | null; onClose(): void }) {
  const [userId, setUserId] = useState<string | null>(null);
  const [role, setRole] = useState<ProjectRole>('viewer');
  const [teamId, setTeamId] = useState<string | null>(null);
  const [teamRole, setTeamRole] = useState<ProjectRole>('viewer');
  const [actionError, setActionError] = useState('');
  const load = useCallback(async () => {
    const [memberResult, directory, teamDirectory, teamAccess] = await Promise.all([
      api<{ members: ProjectMember[] }>(`/projects/${project!.id}/direct-members`),
      api<{ users: User[] }>(`/organizations/${project!.organizationId}/members`),
      apiCollection<Team>(`/organizations/${project!.organizationId}/teams`, 'teams'),
      api<{ teams: ProjectTeamAccess[] }>(`/projects/${project!.id}/teams`),
    ]);
    return { members: memberResult.members, users: directory.users, teams: teamDirectory, teamAccess: teamAccess.teams };
  }, [project]);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load project access', Boolean(project));
  useEffect(() => { setUserId(null); setRole('viewer'); setTeamId(null); setTeamRole('viewer'); setActionError(''); }, [project?.id]);
  const members = data?.members ?? [];
  const users = data?.users ?? [];
  const teams = data?.teams ?? [];
  const teamAccess = data?.teamAccess ?? [];
  const available = users.filter((candidate) => !members.some((member) => member.user.id === candidate.id));
  const availableTeams = teams.filter((candidate) => !teamAccess.some((access) => access.team.id === candidate.id));

  const add = async () => {
    setActionError('');
    try {
      await api(`/projects/${project!.id}/members/${userId!}`, { method: 'PUT', ...jsonBody({ role }) });
      setUserId(null);
      await reload();
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : 'Unable to add project member');
    }
  };

  const addTeam = async () => {
    setActionError('');
    try {
      await api(`/projects/${project!.id}/teams/${teamId!}`, { method: 'PUT', ...jsonBody({ role: teamRole }) });
      setTeamId(null);
      await reload();
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : 'Unable to add team access');
    }
  };

  const removeTeam = async (id: string) => {
    setActionError('');
    try {
      await api(`/projects/${project!.id}/teams/${id}`, { method: 'DELETE' });
      await reload();
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : 'Unable to remove team access');
    }
  };

  const remove = async (id: string) => {
    setActionError('');
    try {
      await api(`/projects/${project!.id}/members/${id}`, { method: 'DELETE' });
      await reload();
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : 'Unable to remove project member');
    }
  };

  return <Modal opened={Boolean(project)} onClose={onClose} title={`Access · ${project?.name ?? ''}`} centered size="lg">
    <Stack>
      {error && <AsyncError title="Project access unavailable" detail={error} onRetry={() => void reload()} />}
      {actionError && <Alert color="red">{actionError}</Alert>}
      <Group gap="xs"><IconUsersGroup size={19} aria-hidden="true" /><Title order={2} size="h4">Teams</Title></Group>
      <Grid align="end"><Grid.Col span={{ base: 12, sm: 7 }}><Select label="Add team" searchable placeholder="Choose a team" data={availableTeams.map((candidate) => ({ value: candidate.id, label: candidate.name }))} value={teamId} onChange={setTeamId} /></Grid.Col><Grid.Col span={{ base: 7, sm: 3 }}><Select label="Team role" data={[{ value: 'editor', label: 'Editor' }, { value: 'viewer', label: 'Viewer' }]} value={teamRole} onChange={(value) => setTeamRole(value as ProjectRole)} /></Grid.Col><Grid.Col span={{ base: 5, sm: 2 }}><Button w="100%" aria-label="Add project team" onClick={() => void addTeam()} disabled={!teamId}><IconUsersGroup size={18} /></Button></Grid.Col></Grid>
      {loading && !data ? <Skeleton h={80} /> : teamAccess.map((access) => <Group key={access.team.id} justify="space-between"><Text fw={600}>{access.team.name}</Text><Group><Badge variant="light">{access.role}</Badge><ActionIcon color="red" variant="subtle" aria-label={`Remove ${access.team.name} team access`} onClick={() => void removeTeam(access.team.id)}><IconTrash size={17} /></ActionIcon></Group></Group>)}
      {!loading && teamAccess.length === 0 && <Text size="sm" c="dimmed">No teams have access.</Text>}
      <Grid align="end"><Grid.Col span={{ base: 12, sm: 7 }}><Select label="Add user" searchable placeholder="Choose a user" data={available.map((candidate) => ({ value: candidate.id, label: `${candidate.displayName} · ${candidate.email}` }))} value={userId} onChange={setUserId} /></Grid.Col><Grid.Col span={{ base: 7, sm: 3 }}><Select label="Role" data={[{ value: 'editor', label: 'Editor' }, { value: 'viewer', label: 'Viewer' }]} value={role} onChange={(value) => setRole(value as ProjectRole)} /></Grid.Col><Grid.Col span={{ base: 5, sm: 2 }}><Button w="100%" aria-label="Add project member" onClick={() => void add()} disabled={!userId}><IconUserPlus size={18} /></Button></Grid.Col></Grid>
      <Divider />
      <Title order={2} size="h4">People</Title>
      {loading && !data ? <Skeleton h={100} /> : members.map((member) => <Group key={member.user.id} justify="space-between"><div><Text fw={600}>{member.user.displayName}</Text><Text size="xs" c="dimmed">{member.user.email}</Text></div><Group><Badge variant="light">{member.role}</Badge>{member.role !== 'owner' && <ActionIcon color="red" variant="subtle" aria-label={`Remove ${member.user.displayName} access`} onClick={() => void remove(member.user.id)}><IconTrash size={17} /></ActionIcon>}</Group></Group>)}
    </Stack>
  </Modal>;
}
