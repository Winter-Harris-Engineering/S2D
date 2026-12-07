import { Alert, Badge, Button, Card, Divider, Group, PasswordInput, Stack, Text, TextInput, Title } from '@mantine/core';
import { useForm } from '@mantine/form';
import { notifications } from '@mantine/notifications';
import { IconDeviceDesktop, IconKey, IconTerminal2, IconUser } from '@tabler/icons-react';
import { useCallback, useState } from 'react';
import { api, jsonBody } from '../api';
import { useAuth } from '../auth';
import { AsyncError } from '../components/AsyncState';
import { AccountSignIn } from '../components/AccountSignIn';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { AccountSession } from '../types';

export function AccountPage() {
  const auth = useAuth();
  const [sessionActionError, setSessionActionError] = useState('');
  const profile = useForm({
    initialValues: { displayName: auth.user?.displayName ?? '', email: auth.user?.email ?? '' },
    validate: {
      displayName: (value) => value.trim().length < 2 ? 'Use at least 2 characters' : null,
      email: (value) => /^\S+@\S+\.\S+$/.test(value) ? null : 'Enter a valid email address',
    },
  });
  const password = useForm({
    initialValues: { currentPassword: '', newPassword: '', confirmPassword: '' },
    validate: {
      currentPassword: (value) => value ? null : 'Enter your current password',
      newPassword: (value) => value.length < 12 ? 'Use at least 12 characters' : null,
      confirmPassword: (value, values) => value !== values.newPassword ? 'Passwords do not match' : null,
    },
  });

  const loadSessions = useCallback(async () => {
    const response = await api<{ sessions: AccountSession[] }>('/account/sessions');
    return response.sessions;
  }, []);
  const { data, loading: loadingSessions, error: sessionError, reload: reloadSessions } = useAsyncResource(loadSessions, 'Unable to load sessions');
  const sessions = data ?? [];

  const saveProfile = profile.onSubmit(async (values) => {
    try {
      await api('/account/profile', { method: 'PATCH', ...jsonBody(values) });
      await auth.refresh();
      notifications.show({ color: 'teal', message: 'Account profile updated' });
    } catch (cause) {
      profile.setErrors({ email: cause instanceof Error ? cause.message : 'Unable to update profile' });
    }
  });

  const changePassword = password.onSubmit(async ({ currentPassword, newPassword }) => {
    try {
      await api('/account/password', { method: 'POST', ...jsonBody({ currentPassword, newPassword }) });
      password.reset();
      await reloadSessions();
      notifications.show({ color: 'teal', message: 'Password updated; other sessions were signed out' });
    } catch (cause) {
      password.setErrors({ currentPassword: cause instanceof Error ? cause.message : 'Unable to update password' });
    }
  });

  const revoke = async (session: AccountSession) => {
    try {
      await api(`/account/sessions/${encodeURIComponent(session.id)}`, { method: 'DELETE' });
      setSessionActionError('');
      await reloadSessions();
      notifications.show({ color: 'teal', message: 'Session revoked' });
    } catch (cause) {
      setSessionActionError(cause instanceof Error ? cause.message : 'Unable to revoke session');
    }
  };

  const revokeOthers = async () => {
    try {
      await api('/account/sessions', { method: 'DELETE' });
      setSessionActionError('');
      await reloadSessions();
      notifications.show({ color: 'teal', message: 'Other sessions revoked' });
    } catch (cause) {
      setSessionActionError(cause instanceof Error ? cause.message : 'Unable to revoke sessions');
    }
  };

  return <Stack maw={920} mx="auto" gap="lg">
    <Title order={1}>Account</Title>
    <Card withBorder radius="lg" p="lg">
      <Group gap="sm" mb="md"><IconUser size={20} /><Title order={2} size="h3">Profile</Title></Group>
      <form onSubmit={saveProfile}><Stack>
        <TextInput label="Display name" required {...profile.getInputProps('displayName')} />
        <TextInput label="Email" type="email" required {...profile.getInputProps('email')} />
        <Group justify="flex-end"><Button type="submit">Save profile</Button></Group>
      </Stack></form>
    </Card>
    <AccountSignIn><Card withBorder radius="lg" p="lg">
      <Group gap="sm" mb="md"><IconKey size={20} /><Title order={2} size="h3">Password</Title></Group>
      <form onSubmit={changePassword}><Stack>
        <PasswordInput label="Current password" autoComplete="current-password" {...password.getInputProps('currentPassword')} />
        <PasswordInput label="New password" description="At least 12 characters" autoComplete="new-password" {...password.getInputProps('newPassword')} />
        <PasswordInput label="Confirm new password" autoComplete="new-password" {...password.getInputProps('confirmPassword')} />
        <Group justify="flex-end"><Button type="submit">Update password</Button></Group>
      </Stack></form>
    </Card></AccountSignIn>
    <Card withBorder radius="lg" p="lg">
      <Group justify="space-between" align="start" mb="md">
        <Title order={2} size="h3">Active sessions</Title>
        <Button variant="default" disabled={!sessions.some((session) => !session.current)} onClick={() => void revokeOthers()}>Revoke other sessions</Button>
      </Group>
      {sessionError && <AsyncError title="Sessions unavailable" detail={sessionError} onRetry={() => void reloadSessions()} />}
      {sessionActionError && <Alert color="red">{sessionActionError}</Alert>}
      {loadingSessions ? <Text c="dimmed">Loading sessions…</Text> : <Stack gap={0}>
        {sessions.map((session, index) => <div key={session.id}>
          {index > 0 && <Divider />}
          <Group justify="space-between" py="md" wrap="nowrap">
            <Group wrap="nowrap">
              {session.kind === 'cli' ? <IconTerminal2 size={22} /> : <IconDeviceDesktop size={22} />}
              <div><Group gap="xs"><Text fw={650}>{session.kind === 'cli' ? 's2d CLI' : 'Web browser'}</Text>{session.current && <Badge color="teal" variant="light">Current</Badge>}</Group><Text size="sm" c="dimmed">Started {formatDate(session.createdAt)} · Expires {formatDate(session.expiresAt)}</Text></div>
            </Group>
            {!session.current && <Button size="xs" variant="light" color="red" onClick={() => void revoke(session)}>Revoke</Button>}
          </Group>
        </div>)}
      </Stack>}
    </Card>
  </Stack>;
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value));
}
