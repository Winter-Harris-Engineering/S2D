import { Alert, Button, Group, Modal, PasswordInput, Stack, Table, Text, TextInput } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useCallback, useEffect, useState } from 'react';
import { api, jsonBody } from '../../api';
import type { AuditEvent } from '../../extendedTypes';
import type { User } from '../../types';
import { AsyncError } from '../AsyncState';
import { useAsyncResource } from '../../hooks/useAsyncResource';

export function ResetPasswordDialog({ user, onClose }: { user: User | null; onClose(): void }) {
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [error, setError] = useState('');
  useEffect(() => { if (user) { setPassword(''); setConfirm(''); setError(''); } }, [user]);
  const reset = async () => {
    setError('');
    if (password !== confirm) { setError('Passwords do not match'); return; }
    try {
      await api(`/admin/users/${user!.id}/reset-password`, { method: 'POST', ...jsonBody({ password }) });
      notifications.show({ color: 'teal', message: `Password reset for ${user!.displayName}; all sessions were revoked` });
      onClose();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to reset password');
    }
  };
  return <Modal opened={Boolean(user)} onClose={onClose} title={`Reset password · ${user?.displayName ?? ''}`} centered><Stack>{error && <Alert color="red">{error}</Alert>}<Text size="sm" c="dimmed">Set a temporary password and share it through a trusted channel. Every active browser and CLI session will be revoked.</Text><PasswordInput label="Temporary password" description="At least 12 characters" value={password} onChange={(event) => setPassword(event.currentTarget.value)} /><PasswordInput label="Confirm temporary password" value={confirm} onChange={(event) => setConfirm(event.currentTarget.value)} /><Group justify="flex-end"><Button disabled={password.length < 12 || !confirm} onClick={() => void reset()}>Reset password</Button></Group></Stack></Modal>;
}

interface AuditPage {
  events: AuditEvent[];
  page: { total: number; nextCursor?: string };
}

export function AuditPanel() {
  const [input, setInput] = useState('');
  const [submitted, setSubmitted] = useState({ value: '', nonce: 0 });
  const [cursors, setCursors] = useState(['']);
  const cursor = cursors[cursors.length - 1];
  const load = useCallback(() => {
    const parameters = new URLSearchParams({ limit: '50' });
    if (submitted.value) parameters.set('q', submitted.value);
    if (cursor) parameters.set('cursor', cursor);
    return api<AuditPage>(`/admin/audit?${parameters}`);
  }, [cursor, submitted]);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load audit events');
  const search = () => {
    setCursors(['']);
    setSubmitted((current) => ({ value: input.trim(), nonce: current.nonce + 1 }));
  };
  return <Stack>
    <Group justify="space-between">
      <Text fw={650}>Security-sensitive changes</Text>
      <Group gap="xs"><TextInput aria-label="Search audit events" placeholder="Search audit log" value={input} maxLength={200} onChange={(event) => setInput(event.currentTarget.value)} /><Button variant="light" onClick={search}>Search</Button><Button variant="subtle" onClick={() => void reload()}>Refresh</Button></Group>
    </Group>
    {error && <AsyncError title="Audit log unavailable" detail={error} onRetry={() => void reload()} />}
    {loading && <Text c="dimmed">Loading audit events…</Text>}
    {!loading && !error && data && <>
      <Text size="sm" c="dimmed">Page {cursors.length} · {data.page.total} matching events</Text>
      <Table.ScrollContainer minWidth={760}><Table striped highlightOnHover><Table.Thead><Table.Tr><Table.Th>When</Table.Th><Table.Th>Actor</Table.Th><Table.Th>Action</Table.Th><Table.Th>Target</Table.Th><Table.Th>Detail</Table.Th></Table.Tr></Table.Thead><Table.Tbody>{data.events.map((event) => <Table.Tr key={event.id}><Table.Td><Text size="sm">{new Date(event.createdAt).toLocaleString()}</Text></Table.Td><Table.Td><Text size="sm">{event.actor?.displayName ?? 'System'}</Text></Table.Td><Table.Td><Text size="sm" ff="monospace">{event.action}</Text></Table.Td><Table.Td><Text size="sm">{event.targetType} · {event.targetName}</Text></Table.Td><Table.Td><Text size="sm">{event.detail}</Text></Table.Td></Table.Tr>)}</Table.Tbody></Table></Table.ScrollContainer>
      {data.events.length === 0 && <Text c="dimmed">No audit events match this search.</Text>}
      <Group justify="flex-end"><Button variant="subtle" disabled={cursors.length === 1} onClick={() => setCursors((current) => current.slice(0, -1))}>Previous</Button><Button variant="subtle" disabled={!data.page.nextCursor} onClick={() => setCursors((current) => [...current, data.page.nextCursor!])}>Next</Button></Group>
    </>}
  </Stack>;
}
