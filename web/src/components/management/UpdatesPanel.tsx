import { Alert, Anchor, Button, Code, Group, PasswordInput, Stack, Switch, Text, TextInput } from '@mantine/core';
import { useLayoutEffect, useState } from 'react';
import { api, jsonBody } from '../../api';

export interface UpdateStatus {
  currentVersion: string;
  repository: string;
  defaultRepository: string;
  automaticChecks: boolean;
  tokenConfigured: boolean;
  lastChecked: string | null;
  latestVersion: string | null;
  updateAvailable: boolean;
  releaseUrl: string | null;
  error: string | null;
}

export function UpdatesPanel({ status, loadError, refresh }: { status: UpdateStatus | null; loadError: string; refresh(): Promise<void> }) {
  const [repository, setRepository] = useState('');
  const [token, setToken] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  useLayoutEffect(() => {
    if (status) setRepository(status.repository);
  }, [status?.repository]);

  if (!status) return loadError ? <Alert color="red">{loadError}</Alert> : null;

  const send = async (path: string, method: 'POST' | 'PUT' | 'DELETE', body?: unknown) => {
    setBusy(true);
    setError('');
    try {
      await api(`/admin/updates${path}`, { method, ...(body === undefined ? {} : jsonBody(body)) });
      if (path === '/token') setToken('');
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Update request failed');
    } finally {
      setBusy(false);
    }
  };
  const saveSettings = (changes: { repository?: string; automaticChecks?: boolean }) =>
    void send('/settings', 'PUT', { repository: status.repository, automaticChecks: status.automaticChecks, ...changes });

  return <Stack align="flex-start" gap="md">
    <Text size="sm">Current version: {status.currentVersion}</Text>
    {status.updateAvailable ? (
      <Alert color="blue" title={`S2D ${status.latestVersion} is available`} w="100%" maw={640}>
        <Stack gap="xs">
          <Text size="sm">In the S2D installation folder on the server, run:</Text>
          <Code block>./update-s2d.sh</Code>
          <Text size="sm">On Windows, run this in PowerShell instead:</Text>
          <Code block>powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\update-s2d.ps1</Code>
          <Text size="sm">The script backs up the database, applies the release's Compose file, and restarts S2D.</Text>
          {status.releaseUrl && <Anchor href={status.releaseUrl} target="_blank" rel="noreferrer" size="sm">Release notes</Anchor>}
        </Stack>
      </Alert>
    ) : status.latestVersion && <Text size="sm">S2D is up to date.</Text>}
    {status.lastChecked && <Text size="sm" c="dimmed">Last checked {new Date(status.lastChecked).toLocaleString()}</Text>}
    <Button variant="default" loading={busy} onClick={() => void send('/check', 'POST')}>Check for updates</Button>
    <Switch label="Check for updates automatically" description="Checks the release repository once a day." checked={status.automaticChecks} disabled={busy} onChange={(event) => saveSettings({ automaticChecks: event.currentTarget.checked })} />
    <TextInput label="Release repository" description="The GitHub or GitHub Enterprise Server repository that publishes S2D releases." value={repository} onChange={(event) => setRepository(event.currentTarget.value)} w="100%" maw={500} />
    <Group>
      <Button variant="default" disabled={busy || !repository.trim() || repository.trim() === status.repository} onClick={() => saveSettings({ repository: repository.trim() })}>Save repository</Button>
      {status.repository !== status.defaultRepository && <Button variant="subtle" disabled={busy} onClick={() => saveSettings({ repository: status.defaultRepository })}>Use the official repository</Button>}
    </Group>
    <Group align="end">
      <PasswordInput label="Access token" description="Needed only for a private repository. Saved encrypted on this server." value={token} onChange={(event) => setToken(event.currentTarget.value)} w={320} />
      <Button variant="default" disabled={busy || !token.trim()} onClick={() => void send('/token', 'PUT', { token: token.trim() })}>Save token</Button>
      {status.tokenConfigured && <Button variant="default" disabled={busy} onClick={() => void send('/token', 'DELETE')}>Remove token</Button>}
    </Group>
    {status.tokenConfigured && <Text size="sm">An access token is saved for this repository's host.</Text>}
    {(error || status.error) && <Alert color="red">{error || status.error}</Alert>}
  </Stack>;
}
