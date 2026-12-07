import { MantineProvider } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import type { SSOSettings } from '../sso';
import { SSOConfigurationPage } from './SSOConfigurationPage';

vi.mock('../api', async (importOriginal) => ({ ...await importOriginal<typeof import('../api')>(), api: vi.fn() }));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
const apiMock = vi.mocked(api);
const tenantId = 'aaaaaaaa-1111-4111-8111-111111111111';
const clientId = 'bbbbbbbb-2222-4222-8222-222222222222';
const settings: SSOSettings = {
  configuration: { cloud: 'public' as const, enabled: false, tenantId, clientId },
  secretConfigured: true,
  secretAvailable: true,
  redirectUri: 'https://s2d.example.com/api/v1/auth/entra/callback',
};

function renderSettings() {
  return render(<MantineProvider><MemoryRouter initialEntries={['/admin/sso']}><SSOConfigurationPage /></MemoryRouter></MantineProvider>);
}

describe('SSOConfigurationPage', () => {
  beforeEach(() => {
    apiMock.mockReset().mockResolvedValue(settings);
    vi.mocked(notifications.show).mockReset();
  });

  it('loads redacted settings and provides the Entra setup and access guidance', async () => {
    let resolve!: (value: SSOSettings) => void;
    apiMock.mockReturnValueOnce(new Promise<SSOSettings>((done) => { resolve = done; }));
    renderSettings();
    expect(screen.getByRole('status', { name: 'Loading SSO configuration' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save configuration' })).not.toBeInTheDocument();
    await act(async () => resolve(settings));
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(apiMock).toHaveBeenCalledWith('/admin/sso');
    expect(screen.getByRole('link', { name: 'Administration' })).toHaveAttribute('href', '/admin');
    expect(screen.getByRole('heading', { level: 1, name: 'SSO Configuration' })).toBeInTheDocument();
    for (const name of ['Microsoft Entra ID', 'App Registration', 'Enterprise Application', 'Identity data']) {
      expect(screen.getByRole('heading', { level: 2, name })).toBeInTheDocument();
    }
    expect(screen.getByRole('textbox', { name: 'Directory (tenant) ID' })).toHaveValue(tenantId);
    expect(screen.getByRole('textbox', { name: 'Application (client) ID' })).toHaveValue(clientId);
    expect(screen.getByLabelText('Client secret value')).toHaveValue('');
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('type', 'password');
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('placeholder', 'Saved — leave blank to keep');
    expect(screen.getByLabelText('Client secret value')).toHaveAccessibleDescription('Changing the cloud, tenant or application requires a replacement secret.');
    expect(screen.getByRole('textbox', { name: 'Application (client) ID' })).toHaveAccessibleDescription('Keep this registration when rotating secrets. Replacing the cloud, tenant or application requires an account migration.');
    expect(screen.getByRole('textbox', { name: 'Redirect URI' })).toHaveValue(settings.redirectUri);
    expect(screen.getByRole('textbox', { name: 'Redirect URI' })).toHaveAttribute('readonly');
    expect(screen.getByRole('switch', { name: 'Enable Microsoft sign-in' })).not.toBeChecked();
    const steps = screen.getAllByRole('listitem').map((item) => item.textContent).join(' ');
    expect(steps).toContain('Accounts in this organizational directory only');
    expect(steps).toContain('Web platform');
    expect(steps).toContain('Value, not its Secret ID');
    expect(steps).toContain('openid, profile, and email');
    expect(steps).toContain('Remove the default User.Read');
    expect(steps).toContain('Do not add Graph data permissions or group claims');
    expect(steps).toContain('Assignment required? to Yes');
    expect(steps).toContain('P1 or P2 and does not include nested groups');
    expect(screen.getByText(/New users receive an ordinary S2D account/)).toHaveTextContent('no organization or project access');
    expect(screen.getByText(/New users receive an ordinary S2D account/)).toHaveTextContent('All existing password accounts remain available');
    expect(screen.getByText(/S2D uses name and email/)).toHaveTextContent('Other profile claims are ignored');
    expect(screen.getByText(/S2D uses name and email/)).toHaveTextContent('does not call Microsoft Graph');
    expect(screen.getByText(/Client secrets are encrypted/)).toHaveTextContent('.sso-key');
    expect(screen.getByRole('link', { name: 'Microsoft authorization code setup' })).toHaveAttribute('rel', 'noreferrer');
    expect(screen.getByRole('link', { name: 'Microsoft application assignment' })).toHaveAttribute('href', 'https://learn.microsoft.com/en-us/entra/identity/enterprise-apps/assign-user-or-group-access-portal');
  });

  it.each([
    ['usgovernment', 'Azure US Government (GCC High / DoD)', 'https://portal.azure.us'],
    ['china', 'Azure China (21Vianet)', 'https://portal.azure.cn'],
  ] as const)('selects %s before the tenant and saves its cloud with matching instructions', async (cloud, label, portal) => {
    const saved = { ...settings, configuration: { ...settings.configuration, cloud } };
    apiMock.mockResolvedValueOnce(settings).mockResolvedValue(saved);
    renderSettings();
    const select = await screen.findByRole('combobox', { name: 'Azure cloud' });
    const tenant = screen.getByRole('textbox', { name: 'Directory (tenant) ID' });
    expect(select).toHaveValue('public');
    expect(select).toBeRequired();
    expect(select.compareDocumentPosition(tenant) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Azure Public (Commercial / GCC) portal' })).toHaveAttribute('href', 'https://portal.azure.com');
    fireEvent.change(select, { target: { value: cloud } });
    expect(select).toHaveValue(cloud);
    expect(screen.getByRole('link', { name: label + ' portal' })).toHaveAttribute('href', portal);
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('placeholder', 'Paste the secret value');
    fireEvent.change(screen.getByLabelText('Client secret value'), { target: { value: 'cloud-secret' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save configuration' }));
    await waitFor(() => expect(notifications.show).toHaveBeenCalledOnce());
    expect(apiMock).toHaveBeenCalledWith('/admin/sso', {
      method: 'PUT', body: JSON.stringify({ ...settings.configuration, cloud, clientSecret: 'cloud-secret' }),
    });
    expect(select).toHaveValue(cloud);
    expect(screen.getByLabelText('Client secret value')).toHaveValue('');
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('placeholder', 'Saved — leave blank to keep');
  });

  it.each([
    [new Error('Configuration offline'), 'Configuration offline'],
    ['offline', 'Unable to load SSO configuration'],
  ])('retries a failed configuration request (%s)', async (failure, message) => {
    apiMock.mockRejectedValueOnce(failure);
    renderSettings();
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
    expect(screen.queryByRole('button', { name: 'Save configuration' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('button', { name: 'Save configuration' })).toBeEnabled();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(apiMock).toHaveBeenCalledTimes(2);
  });

  it('saves and enables a registration, clears the secret, and disables SSO without replacing it', async () => {
    const empty = { ...settings, configuration: { cloud: 'public' as const, enabled: false, tenantId: '', clientId: '' }, secretConfigured: false, secretAvailable: false };
    const enabled = { ...settings, configuration: { cloud: 'public' as const, enabled: true, tenantId, clientId } };
    let finishSave!: (value: SSOSettings) => void;
    let finishReload!: (value: SSOSettings) => void;
    apiMock.mockReset()
      .mockResolvedValueOnce(empty)
      .mockReturnValueOnce(new Promise<SSOSettings>((done) => { finishSave = done; }))
      .mockReturnValueOnce(new Promise<SSOSettings>((done) => { finishReload = done; }))
      .mockResolvedValue(settings);
    renderSettings();
    const save = await screen.findByRole('button', { name: 'Save configuration' });
    expect(screen.getByRole('textbox', { name: 'Directory (tenant) ID' })).toBeRequired();
    expect(screen.getByRole('textbox', { name: 'Application (client) ID' })).toBeRequired();
    fireEvent.click(save);
    expect(apiMock).toHaveBeenCalledTimes(1);
    fireEvent.change(screen.getByRole('textbox', { name: 'Directory (tenant) ID' }), { target: { value: tenantId.toUpperCase() } });
    fireEvent.change(screen.getByRole('textbox', { name: 'Application (client) ID' }), { target: { value: clientId.toUpperCase() } });
    fireEvent.change(screen.getByLabelText('Client secret value'), { target: { value: 'new-secret-value' } });
    fireEvent.click(screen.getByRole('switch', { name: 'Enable Microsoft sign-in' }));
    fireEvent.click(save);
    expect(apiMock).toHaveBeenLastCalledWith('/admin/sso', {
      method: 'PUT', body: JSON.stringify({ cloud: 'public', enabled: true, tenantId: tenantId.toUpperCase(), clientId: clientId.toUpperCase(), clientSecret: 'new-secret-value' }),
    });
    expect(save).toBeDisabled();
    expect(screen.getByLabelText('Client secret value')).toBeDisabled();
    expect(screen.getByRole('switch', { name: 'Enable Microsoft sign-in' })).toBeDisabled();
    fireEvent.click(save);
    expect(apiMock).toHaveBeenCalledTimes(2);
    await act(async () => finishSave(enabled));
    expect(screen.getByLabelText('Client secret value')).toHaveValue('');
    expect(screen.getByRole('textbox', { name: 'Directory (tenant) ID' })).toHaveValue(tenantId);
    expect(save).toBeDisabled();
    await act(async () => finishReload(enabled));
    expect(save).toBeEnabled();
    expect(screen.getByText('Enabled', { exact: true })).toBeInTheDocument();
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('placeholder', 'Saved — leave blank to keep');
    expect(notifications.show).toHaveBeenCalledWith({ color: 'teal', message: 'SSO configuration saved' });
    expect(document.body).not.toHaveTextContent('new-secret-value');
    fireEvent.click(screen.getByRole('switch', { name: 'Enable Microsoft sign-in' }));
    fireEvent.click(save);
    await waitFor(() => expect(screen.getByText('Disabled', { exact: true })).toBeInTheDocument());
    expect(apiMock).toHaveBeenCalledWith('/admin/sso', {
      method: 'PUT', body: JSON.stringify({ cloud: 'public', enabled: false, tenantId, clientId, clientSecret: '' }),
    });
  });

  it.each([
    [new Error('Enter a replacement secret'), 'Enter a replacement secret'],
    [null, 'Unable to save SSO configuration'],
  ])('reports a save failure and allows a corrected retry (%s)', async (failure, message) => {
    apiMock.mockReset().mockResolvedValueOnce(settings).mockRejectedValueOnce(failure).mockResolvedValue(settings);
    renderSettings();
    const save = await screen.findByRole('button', { name: 'Save configuration' });
    fireEvent.click(save);
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
    expect(save).toBeEnabled();
    expect(notifications.show).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('Client secret value'), { target: { value: 'replacement-secret' } });
    fireEvent.click(save);
    await waitFor(() => expect(notifications.show).toHaveBeenCalledOnce());
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Client secret value')).toHaveValue('');
    expect(apiMock).toHaveBeenCalledWith('/admin/sso', {
      method: 'PUT', body: JSON.stringify({ ...settings.configuration, clientSecret: 'replacement-secret' }),
    });
  });

  it('replaces an unavailable secret and keeps it cleared when the follow-up reload fails', async () => {
    apiMock.mockReset()
      .mockResolvedValueOnce({ ...settings, secretAvailable: false })
      .mockResolvedValueOnce(settings)
      .mockRejectedValueOnce(new Error('Refresh offline'))
      .mockResolvedValue(settings);
    renderSettings();
    expect(await screen.findByRole('alert')).toHaveTextContent('The saved secret cannot be decrypted');
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('placeholder', 'Paste the secret value');
    fireEvent.change(screen.getByLabelText('Client secret value'), { target: { value: 'replacement-secret' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save configuration' }));
    expect(await screen.findByText('Refresh offline')).toBeInTheDocument();
    expect(screen.getByLabelText('Client secret value')).toHaveValue('');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    expect(screen.getByLabelText('Client secret value')).toHaveAttribute('placeholder', 'Saved — leave blank to keep');
  });

  it('configures GitHub.com and an Enterprise Server with redacted credentials', async () => {
    const github = { configuration: { enabled: false, mode: 'public' as const, enterpriseUrl: '', clientId: '' }, secretConfigured: false, secretAvailable: false, redirectUri: 'https://s2d.example.com/api/v1/auth/github/callback' };
    const withGitHub = { ...settings, github };
    const saved = { ...github, configuration: { ...github.configuration, enabled: true, mode: 'enterprise' as const, enterpriseUrl: 'https://ghe.example.com', clientId: 'Iv1.fixture' }, secretConfigured: true, secretAvailable: true };
    apiMock.mockReset().mockResolvedValueOnce(withGitHub).mockResolvedValueOnce(saved).mockResolvedValue(withGitHub);
    renderSettings();
    expect(await screen.findByRole('heading', { name: 'GitHub', level: 2 })).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'GitHub service' })).toHaveValue('public');
    expect(screen.getByRole('textbox', { name: 'GitHub callback URL' })).toHaveValue(github.redirectUri);
    expect(screen.getByText(/Users need a verified primary email/)).toBeInTheDocument();
    const service = screen.getByRole('combobox', { name: 'GitHub service' });
    fireEvent.change(service, { target: { value: 'enterprise' } });
    expect(screen.getByText(/Create an OAuth app on your GitHub Enterprise Server/)).toBeInTheDocument();
    fireEvent.change(screen.getByRole('textbox', { name: 'Enterprise Server URL' }), { target: { value: 'https://ghe.example.com' } });
    fireEvent.change(screen.getByRole('textbox', { name: 'GitHub OAuth client ID' }), { target: { value: 'Iv1.fixture' } });
    fireEvent.change(screen.getByLabelText('GitHub OAuth client secret'), { target: { value: 'new-github-secret' } });
    fireEvent.click(screen.getByRole('switch', { name: 'Enable GitHub sign-in' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save GitHub configuration' }));
    await waitFor(() => expect(notifications.show).toHaveBeenCalledExactlyOnceWith({ color: 'teal', message: 'GitHub sign-in configuration saved' }));
    expect(apiMock).toHaveBeenCalledWith('/admin/github-sso', { method: 'PUT', body: JSON.stringify({ enabled: true, mode: 'enterprise', enterpriseUrl: 'https://ghe.example.com', clientId: 'Iv1.fixture', clientSecret: 'new-github-secret' }) });
    expect(screen.getByLabelText('GitHub OAuth client secret')).toHaveValue('');
  });

  it.each([
    [new Error('GitHub registration rejected'), 'GitHub registration rejected'],
    [null, 'Unable to save GitHub sign-in configuration'],
  ])('reports a GitHub configuration error (%s)', async (failure, message) => {
    const github = { configuration: { enabled: true, mode: 'public' as const, enterpriseUrl: '', clientId: 'Iv1.fixture' }, secretConfigured: true, secretAvailable: false, redirectUri: 'https://s2d.example.com/api/v1/auth/github/callback' };
    apiMock.mockReset().mockResolvedValueOnce({ ...settings, github }).mockRejectedValueOnce(failure);
    renderSettings();
    const save = await screen.findByRole('button', { name: 'Save GitHub configuration' });
    expect(screen.getByText(/saved GitHub secret cannot be decrypted/)).toBeInTheDocument();
    expect(screen.getByLabelText('GitHub OAuth client secret')).toHaveAttribute('placeholder', 'Paste the client secret');
    fireEvent.click(save);
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(save).toBeEnabled();
  });
});
