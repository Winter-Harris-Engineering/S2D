import { Alert, Button, Text } from '@mantine/core';
import { useCallback } from 'react';
import { useLocation } from 'react-router-dom';
import { api } from '../api';
import { useAsyncResource } from '../hooks/useAsyncResource';
import { githubErrorMessage, ssoErrorMessage } from '../sso';
import { AsyncError } from './AsyncState';

export function MicrosoftSignIn({ returnTo }: { returnTo: string }) {
  const load = useCallback(() => api<{ enabled: boolean; githubEnabled: boolean }>('/auth/sso'), []);
  const { data, error, loading, reload } = useAsyncResource(load, 'Sign-in methods are unavailable');
  const message = ssoErrorMessage(useLocation().search);
  const githubMessage = githubErrorMessage(useLocation().search);
  return <>
    {message && <Alert color="red">{message}</Alert>}
    {githubMessage && <Alert color="red">{githubMessage}</Alert>}
    {loading && <Text role="status" size="sm" c="dimmed">Checking sign-in methods…</Text>}
    {error && <AsyncError title="Sign-in methods unavailable" detail={error} onRetry={() => void reload()} />}
    {data?.enabled && <Button component="a" href={`/api/v1/auth/entra/start?returnTo=${encodeURIComponent(returnTo)}`} size="md" variant="default">Sign in with Microsoft</Button>}
    {data?.githubEnabled && <Button component="a" href={`/api/v1/auth/github/start?returnTo=${encodeURIComponent(returnTo)}`} size="md" variant="default">Sign in with GitHub</Button>}
  </>;
}
