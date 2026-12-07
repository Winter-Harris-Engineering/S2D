import { Alert, Badge, Button, Card, Fieldset, Group, PasswordInput, Stack, Text, Title } from '@mantine/core';
import { useCallback, useState, type ReactNode } from 'react';
import { useLocation } from 'react-router-dom';
import { api, jsonBody } from '../api';
import { useAsyncResource } from '../hooks/useAsyncResource';
import { githubErrorMessage, navigateToGitHub, navigateToMicrosoft, ssoErrorMessage } from '../sso';
import { AsyncError } from './AsyncState';

export function AccountSignIn({ children }: { children: ReactNode }) {
  const load = useCallback(() => api<{ linked: boolean; enabled: boolean; githubLinked: boolean; githubEnabled: boolean; passwordLogin: boolean }>('/account/sso'), []);
  const { data, error, loading, reload } = useAsyncResource(load, 'Unable to load sign-in methods');
  const [password, setPassword] = useState('');
  const [linkError, setLinkError] = useState('');
  const [busy, setBusy] = useState(false);
  const [githubPassword, setGitHubPassword] = useState('');
  const [githubLinkError, setGitHubLinkError] = useState('');
  const [githubBusy, setGitHubBusy] = useState(false);
  const callbackError = ssoErrorMessage(useLocation().search);
  const githubCallbackError = githubErrorMessage(useLocation().search);
  const connect = async (event: React.FormEvent) => {
    event.preventDefault(); setBusy(true); setLinkError('');
    try {
      const response = await api<{ url: string }>('/account/sso/link', { method: 'POST', ...jsonBody({ password }) });
      setPassword(''); navigateToMicrosoft(response.url);
    } catch (cause) { setLinkError(cause instanceof Error ? cause.message : 'Unable to connect Microsoft'); }
    finally { setBusy(false); }
  };
  const connectGitHub = async (event: React.FormEvent) => {
    event.preventDefault(); setGitHubBusy(true); setGitHubLinkError('');
    try {
      const response = await api<{ url: string }>('/account/github/link', { method: 'POST', ...jsonBody({ password: githubPassword }) });
      setGitHubPassword(''); navigateToGitHub(response.url);
    } catch (cause) { setGitHubLinkError(cause instanceof Error ? cause.message : 'Unable to connect GitHub'); }
    finally { setGitHubBusy(false); }
  };
  return <>
    {loading && <Text role="status" c="dimmed">Loading sign-in methods…</Text>}
    {data?.passwordLogin && children}
    {error && <AsyncError title="Sign-in methods unavailable" detail={error} onRetry={() => void reload()} />}
    {callbackError && <Alert color="red">{callbackError}</Alert>}
    {githubCallbackError && <Alert color="red">{githubCallbackError}</Alert>}
    {(data?.enabled || data?.linked) && <Card withBorder radius="lg" p="lg"><Stack>
      <Group justify="space-between"><Title order={2} size="h3">Microsoft sign-in</Title>{data.linked && <Badge color="teal">Connected</Badge>}</Group>
      {data.linked ? <Text size="sm">Microsoft updates your name and email when you sign in. Your S2D permissions remain managed here.</Text> : <form onSubmit={(event) => void connect(event)}><Fieldset variant="unstyled" disabled={busy}><Stack>
        <Text size="sm">Connect your Microsoft account to keep this S2D account and its existing access. Confirm your S2D password, then choose your Microsoft account.</Text>
        {linkError && <Alert color="red">{linkError}</Alert>}
        <PasswordInput label="Password to connect Microsoft" autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.currentTarget.value)} />
        <Group justify="flex-end"><Button type="submit" loading={busy}>Connect Microsoft account</Button></Group>
      </Stack></Fieldset></form>}
    </Stack></Card>}
    {(data?.githubEnabled || data?.githubLinked) && <Card withBorder radius="lg" p="lg"><Stack>
      <Group justify="space-between"><Title order={2} size="h3">GitHub sign-in</Title>{data.githubLinked && <Badge color="teal">Connected</Badge>}</Group>
      {data.githubLinked ? <Text size="sm">GitHub updates your name and verified email when you sign in. Your S2D permissions remain managed here.</Text> : data.passwordLogin && <form onSubmit={(event) => void connectGitHub(event)}><Fieldset variant="unstyled" disabled={githubBusy}><Stack>
        <Text size="sm">Connect GitHub to keep this S2D account and its access. Confirm your S2D password first.</Text>
        {githubLinkError && <Alert color="red">{githubLinkError}</Alert>}
        <PasswordInput label="Password to connect GitHub" autoComplete="current-password" required value={githubPassword} onChange={(event) => setGitHubPassword(event.currentTarget.value)} />
        <Group justify="flex-end"><Button type="submit" loading={githubBusy}>Connect GitHub account</Button></Group>
      </Stack></Fieldset></form>}
    </Stack></Card>}
  </>;
}
