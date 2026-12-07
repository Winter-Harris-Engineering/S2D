import { Alert, Anchor, Badge, Breadcrumbs, Button, Card, Code, Fieldset, Group, List, NativeSelect, PasswordInput, Skeleton, Stack, Switch, Text, TextInput, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useCallback, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, jsonBody } from '../api';
import { AsyncError } from '../components/AsyncState';
import { useAsyncResource } from '../hooks/useAsyncResource';
import { azureClouds, type AzureCloud, type GitHubSSOSettings, type SSOSettings } from '../sso';

export function SSOConfigurationPage() {
  const load = useCallback(() => api<SSOSettings>('/admin/sso'), []);
  const { data, error, loading, reload } = useAsyncResource(load, 'Unable to load SSO configuration');
  return <Stack maw={960} mx="auto" gap="lg">
    <Breadcrumbs><Anchor component={Link} to="/admin">Administration</Anchor><Text>SSO Configuration</Text></Breadcrumbs>
    <Title order={1}>SSO Configuration</Title>
    {error && <AsyncError title="SSO configuration unavailable" detail={error} onRetry={() => void reload()} />}
    {loading && !data && <Skeleton h={300} role="status" aria-label="Loading SSO configuration" />}
    {data && <SSOForm settings={data} onSaved={reload} />}
    {data?.github && <GitHubForm settings={data.github} onSaved={reload} />}
  </Stack>;
}

function GitHubForm({ settings, onSaved }: { settings: GitHubSSOSettings; onSaved(): Promise<void> }) {
  const [values, setValues] = useState({ ...settings.configuration, clientSecret: '' });
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const save = async (event: React.FormEvent) => {
    event.preventDefault(); setSaving(true); setError('');
    try {
      const saved = await api<GitHubSSOSettings>('/admin/github-sso', { method: 'PUT', ...jsonBody(values) });
      setValues({ ...saved.configuration, clientSecret: '' });
      await onSaved();
      notifications.show({ color: 'teal', message: 'GitHub sign-in configuration saved' });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to save GitHub sign-in configuration');
    } finally { setSaving(false); }
  };
  return <><Card withBorder radius="lg" p="lg"><form onSubmit={(event) => void save(event)}><Fieldset variant="unstyled" disabled={saving}><Stack>
    <Group justify="space-between"><Title order={2} size="h3">GitHub</Title><Badge color={settings.configuration.enabled ? 'teal' : 'gray'}>{settings.configuration.enabled ? 'Enabled' : 'Disabled'}</Badge></Group>
    {error && <Alert color="red">{error}</Alert>}
    {settings.secretConfigured && !settings.secretAvailable && <Alert color="orange">The saved GitHub secret cannot be decrypted. Restore the encryption key or enter a replacement secret.</Alert>}
    <NativeSelect label="GitHub service" required data={[{ value: 'public', label: 'GitHub.com' }, { value: 'enterprise', label: 'GitHub Enterprise Server' }]} value={values.mode} onChange={(event) => setValues({ ...values, mode: event.currentTarget.value as 'public' | 'enterprise', enterpriseUrl: '' })} />
    {values.mode === 'enterprise' && <TextInput label="Enterprise Server URL" type="url" placeholder="https://github.example.com" required value={values.enterpriseUrl} onChange={(event) => setValues({ ...values, enterpriseUrl: event.currentTarget.value })} />}
    <TextInput label="GitHub OAuth client ID" required value={values.clientId} onChange={(event) => setValues({ ...values, clientId: event.currentTarget.value })} />
    <PasswordInput label="GitHub OAuth client secret" autoComplete="new-password" placeholder={settings.secretAvailable && values.mode === settings.configuration.mode && values.enterpriseUrl === settings.configuration.enterpriseUrl && values.clientId === settings.configuration.clientId ? 'Saved — leave blank to keep' : 'Paste the client secret'} value={values.clientSecret} onChange={(event) => setValues({ ...values, clientSecret: event.currentTarget.value })} />
    <Switch label="Enable GitHub sign-in" checked={values.enabled} onChange={(event) => setValues({ ...values, enabled: event.currentTarget.checked })} />
    <Group justify="flex-end"><Button type="submit" loading={saving}>Save GitHub configuration</Button></Group>
  </Stack></Fieldset></form></Card>
  <Card withBorder radius="lg" p="lg"><Stack>
    <Title order={2} size="h3">GitHub OAuth app</Title>
    <List type="ordered" spacing="sm">
      <List.Item>Create an OAuth app on {values.mode === 'public' ? 'GitHub.com' : 'your GitHub Enterprise Server'}. Set its authorization callback URL to the value below.</List.Item>
      <List.Item>Copy the OAuth app's client ID and generate a client secret. Enter both above, then enable GitHub sign-in.</List.Item>
      <List.Item>S2D requests only <Code>read:user</Code> and <Code>user:email</Code>. Users need a verified primary email. S2D uses their numeric GitHub account ID, never their changeable username, to recognize them.</List.Item>
      <List.Item>New GitHub users receive ordinary S2D accounts without organization or project access. Grant access in S2D. CLI login uses the same browser sign-in.</List.Item>
    </List>
    <TextInput label="GitHub callback URL" value={settings.redirectUri} readOnly />
    <Anchor href="https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/creating-an-oauth-app" target="_blank" rel="noreferrer">Create a GitHub OAuth app</Anchor>
  </Stack></Card></>;
}

function SSOInstructions({ cloud, redirectUri }: { cloud: AzureCloud; redirectUri: string }) {
  return <>
      <Card withBorder radius="lg" p="lg"><Stack>
        <Title order={2} size="h3">App Registration</Title>
        <List type="ordered" spacing="sm">
          <List.Item>In the <Anchor href={azureClouds[cloud].portal} target="_blank" rel="noreferrer">{azureClouds[cloud].label} portal</Anchor>, open Microsoft Entra ID → App registrations and create an app registration for <strong>Accounts in this organizational directory only</strong>.</List.Item>
          <List.Item>Add a <strong>Web</strong> platform with the redirect URI below. Leave implicit grants and public client flows disabled.</List.Item>
          <List.Item>Copy the Directory (tenant) ID and Application (client) ID into S2D.</List.Item>
          <List.Item>Under Certificates &amp; secrets, create a client secret. Paste its <strong>Value</strong>, not its Secret ID, into S2D. Replace it before it expires.</List.Item>
          <List.Item>Use only the delegated OpenID permissions <Code>openid</Code>, <Code>profile</Code>, and <Code>email</Code>. Remove the default <Code>User.Read</Code> permission if present and grant administrator consent. Do not add Graph data permissions or group claims.</List.Item>
          <List.Item>Ensure assigned users have a name and email. If needed, add <Code>email</Code> under Token configuration → Add optional claim → ID. S2D does not substitute a username for a missing email.</List.Item>
        </List>
        <TextInput label="Redirect URI" value={redirectUri} readOnly />
        <Anchor href="https://learn.microsoft.com/en-us/entra/identity-platform/v2-oauth2-auth-code-flow" target="_blank" rel="noreferrer">Microsoft authorization code setup</Anchor>
      </Stack></Card>
      <Card withBorder radius="lg" p="lg"><Stack>
        <Title order={2} size="h3">Enterprise Application</Title>
        <List type="ordered" spacing="sm">
          <List.Item>Open the enterprise application created for this registration. Under Properties, set <strong>Assignment required?</strong> to <strong>Yes</strong>.</List.Item>
          <List.Item>Under Users and groups, assign your development group. Group assignment requires Entra ID P1 or P2 and does not include nested groups.</List.Item>
          <List.Item>Save and enable SSO in S2D, sign out, and choose <strong>Sign in with Microsoft</strong>.</List.Item>
        </List>
        <Text size="sm">New users receive an ordinary S2D account with no organization or project access. Assign their organizations and projects in S2D. All existing password accounts remain available.</Text>
        <Text size="sm">Assignment changes apply to new Entra sign-ins. Existing S2D browser sessions last up to 12 hours; disable the S2D user to revoke browser and CLI access immediately.</Text>
        <Anchor href="https://learn.microsoft.com/en-us/entra/identity/enterprise-apps/assign-user-or-group-access-portal" target="_blank" rel="noreferrer">Microsoft application assignment</Anchor>
      </Stack></Card>
      <Card withBorder radius="lg" p="lg"><Stack>
        <Title order={2} size="h3">Identity data</Title>
        <Text size="sm">S2D uses name and email from the signed identity token and retains its stable subject and issuer to recognize the account. Other profile claims are ignored. S2D does not call Microsoft Graph, read group membership, request offline access, or store Microsoft tokens.</Text>
        <Text size="sm">Client secrets are encrypted on the server. Back up the database and its companion <Code>.sso-key</Code> file together; restoring without the key requires re-entering the client secret. Disabling SSO stops new Microsoft sign-ins without ending existing S2D sessions.</Text>
      </Stack></Card>
  </>;
}

function SSOForm({ settings, onSaved }: { settings: SSOSettings; onSaved(): Promise<void> }) {
  const [values, setValues] = useState({ ...settings.configuration, clientSecret: '' });
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const save = async (event: React.FormEvent) => {
    event.preventDefault(); setSaving(true); setError('');
    try {
      const saved = await api<SSOSettings>('/admin/sso', { method: 'PUT', ...jsonBody(values) });
      setValues({ ...saved.configuration, clientSecret: '' });
      await onSaved();
      notifications.show({ color: 'teal', message: 'SSO configuration saved' });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to save SSO configuration');
    } finally { setSaving(false); }
  };
  return <><Card withBorder radius="lg" p="lg"><form onSubmit={(event) => void save(event)}><Fieldset variant="unstyled" disabled={saving}><Stack>
    <Group justify="space-between"><Title order={2} size="h3">Microsoft Entra ID</Title><Badge color={settings.configuration.enabled ? 'teal' : 'gray'}>{settings.configuration.enabled ? 'Enabled' : 'Disabled'}</Badge></Group>
    {error && <Alert color="red">{error}</Alert>}
    {settings.secretConfigured && !settings.secretAvailable && <Alert color="orange">The saved secret cannot be decrypted. Restore the encryption key or enter a replacement client secret.</Alert>}
    <NativeSelect label="Azure cloud" required data={Object.entries(azureClouds).map(([value, cloud]) => ({ value, label: cloud.label }))} value={values.cloud} onChange={(event) => setValues({ ...values, cloud: event.currentTarget.value as AzureCloud })} />
    <TextInput label="Directory (tenant) ID" required value={values.tenantId} onChange={(event) => setValues({ ...values, tenantId: event.currentTarget.value })} />
    <TextInput label="Application (client) ID" description="Keep this registration when rotating secrets. Replacing the cloud, tenant or application requires an account migration." required value={values.clientId} onChange={(event) => setValues({ ...values, clientId: event.currentTarget.value })} />
    <PasswordInput label="Client secret value" description="Changing the cloud, tenant or application requires a replacement secret." autoComplete="new-password" placeholder={settings.secretAvailable && values.cloud === settings.configuration.cloud && values.tenantId === settings.configuration.tenantId && values.clientId === settings.configuration.clientId ? 'Saved — leave blank to keep' : 'Paste the secret value'} value={values.clientSecret} onChange={(event) => setValues({ ...values, clientSecret: event.currentTarget.value })} />
    <Switch label="Enable Microsoft sign-in" checked={values.enabled} onChange={(event) => setValues({ ...values, enabled: event.currentTarget.checked })} />
    <Group justify="flex-end"><Button type="submit" loading={saving}>Save configuration</Button></Group>
  </Stack></Fieldset></form></Card><SSOInstructions cloud={values.cloud} redirectUri={settings.redirectUri} /></>;
}
