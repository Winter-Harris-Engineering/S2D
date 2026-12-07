import { MantineProvider } from '@mantine/core';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { navigateToGitHub, navigateToMicrosoft } from '../sso';
import { AccountSignIn } from './AccountSignIn';

vi.mock('../api', async (importOriginal) => ({ ...await importOriginal<typeof import('../api')>(), api: vi.fn() }));
vi.mock('../sso', async (importOriginal) => ({ ...await importOriginal<typeof import('../sso')>(), navigateToMicrosoft: vi.fn(), navigateToGitHub: vi.fn() }));
const apiMock = vi.mocked(api);
const passwordAccount = { linked: false, enabled: true, passwordLogin: true };

function renderSignIn(path = '/account') {
  return render(<MantineProvider><MemoryRouter initialEntries={[path]}><AccountSignIn><button>Update password</button></AccountSignIn></MemoryRouter></MantineProvider>);
}

describe('AccountSignIn', () => {
  beforeEach(() => {
    apiMock.mockReset().mockResolvedValue(passwordAccount);
    vi.mocked(navigateToMicrosoft).mockReset();
    vi.mocked(navigateToGitHub).mockReset();
  });

  it('waits for the account methods before showing password controls', async () => {
    let resolve!: (value: typeof passwordAccount) => void;
    apiMock.mockReturnValueOnce(new Promise<typeof passwordAccount>((done) => { resolve = done; }));
    renderSignIn();
    expect(screen.getByRole('status')).toHaveTextContent('Loading sign-in methods…');
    expect(screen.queryByRole('button', { name: 'Update password' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Connect Microsoft account' })).not.toBeInTheDocument();
    await act(async () => resolve({ linked: true, enabled: true, passwordLogin: false }));
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(screen.getByText('Connected')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Update password' })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Password to connect Microsoft/)).not.toBeInTheDocument();
    expect(screen.getByText(/Microsoft updates your name and email/)).toHaveTextContent('Your S2D permissions remain managed here');
  });

  it.each([
    { linked: false, enabled: false, passwordLogin: true },
    { linked: false, enabled: true, passwordLogin: true },
    { linked: true, enabled: true, passwordLogin: true },
    { linked: true, enabled: false, passwordLogin: true },
    { linked: true, enabled: false, passwordLogin: false },
  ])('preserves the available methods for %j', async (methods) => {
    apiMock.mockResolvedValue(methods);
    renderSignIn();
    await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument());
    expect(Boolean(screen.queryByRole('button', { name: 'Update password' }))).toBe(methods.passwordLogin);
    expect(Boolean(screen.queryByRole('heading', { name: 'Microsoft sign-in', level: 2 }))).toBe(methods.enabled || methods.linked);
    expect(Boolean(screen.queryByRole('button', { name: 'Connect Microsoft account' }))).toBe(methods.enabled && !methods.linked);
    expect(Boolean(screen.queryByText('Connected'))).toBe(methods.linked);
    expect(apiMock).toHaveBeenCalledWith('/account/sso');
  });

  it.each([
    [new Error('Sign-in service offline'), 'Sign-in service offline'],
    [null, 'Unable to load sign-in methods'],
  ])('recovers sign-in methods after a load failure (%s)', async (failure, message) => {
    apiMock.mockRejectedValueOnce(failure);
    renderSignIn();
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
    expect(screen.queryByRole('button', { name: 'Update password' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('button', { name: 'Update password' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Connect Microsoft account' })).toBeEnabled();
    expect(apiMock).toHaveBeenCalledTimes(2);
  });

  it('requires the current password, handles a rejection, then connects and clears it before navigation', async () => {
    let resolve!: (value: { url: string }) => void;
    apiMock.mockReset().mockResolvedValueOnce(passwordAccount)
      .mockRejectedValueOnce(new Error('Confirm your current password'))
      .mockReturnValueOnce(new Promise<{ url: string }>((done) => { resolve = done; }));
    renderSignIn();
    const connect = await screen.findByRole('button', { name: 'Connect Microsoft account' });
    const password = screen.getByLabelText(/Password to connect Microsoft/);
    expect(password).toBeRequired();
    expect(password).toHaveAttribute('autocomplete', 'current-password');
    expect(password).toHaveAttribute('type', 'password');
    fireEvent.click(connect);
    expect(apiMock).toHaveBeenCalledTimes(1);
    fireEvent.change(password, { target: { value: 'wrong-password' } });
    fireEvent.click(connect);
    expect(await screen.findByRole('alert')).toHaveTextContent('Confirm your current password');
    expect(navigateToMicrosoft).not.toHaveBeenCalled();
    expect(connect).toBeEnabled();
    fireEvent.change(password, { target: { value: 'current-password' } });
    fireEvent.click(connect);
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(connect).toBeDisabled();
    expect(password).toBeDisabled();
    expect(apiMock).toHaveBeenLastCalledWith('/account/sso/link', { method: 'POST', body: JSON.stringify({ password: 'current-password' }) });
    fireEvent.click(connect);
    expect(apiMock).toHaveBeenCalledTimes(3);
    const url = 'https://login.microsoftonline.com/example/oauth2/v2.0/authorize?state=opaque';
    await act(async () => resolve({ url }));
    expect(navigateToMicrosoft).toHaveBeenCalledExactlyOnceWith(url);
    expect(password).toHaveValue('');
    expect(connect).toBeEnabled();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('shows a safe fallback for a non-Error linking failure', async () => {
    apiMock.mockReset().mockResolvedValueOnce(passwordAccount).mockRejectedValueOnce(null);
    renderSignIn();
    const connect = await screen.findByRole('button', { name: 'Connect Microsoft account' });
    fireEvent.change(screen.getByLabelText(/Password to connect Microsoft/), { target: { value: 'current-password' } });
    fireEvent.click(connect);
    expect(await screen.findByRole('alert')).toHaveTextContent('Unable to connect Microsoft');
    expect(navigateToMicrosoft).not.toHaveBeenCalled();
    expect(connect).toBeEnabled();
  });

  it('shows a callback conflict without losing the existing account methods', async () => {
    renderSignIn('/account?ssoError=conflict&error_description=private-provider-detail');
    expect(screen.getByRole('alert')).toHaveTextContent('This email or Microsoft identity is already associated with an account');
    expect(await screen.findByRole('button', { name: 'Connect Microsoft account' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Update password' })).toBeInTheDocument();
    expect(document.body).not.toHaveTextContent('private-provider-detail');
    expect(navigateToMicrosoft).not.toHaveBeenCalled();
  });

  it('connects a password account to GitHub after a corrected password', async () => {
    const methods = { ...passwordAccount, githubEnabled: true, githubLinked: false };
    apiMock.mockReset().mockResolvedValueOnce(methods).mockRejectedValueOnce(new Error('Confirm your current password')).mockResolvedValueOnce({ url: 'https://github.com/login/oauth/authorize?state=opaque' });
    renderSignIn('/account?githubError=expired&error_description=private');
    const connect = await screen.findByRole('button', { name: 'Connect GitHub account' });
    expect(screen.getByRole('alert')).toHaveTextContent('expired');
    const input = screen.getByLabelText(/Password to connect GitHub/);
    expect(input).toBeRequired();
    fireEvent.change(input, { target: { value: 'wrong' } });
    fireEvent.click(connect);
    expect(await screen.findByText('Confirm your current password')).toBeInTheDocument();
    fireEvent.change(input, { target: { value: 'correct' } });
    fireEvent.click(connect);
    await waitFor(() => expect(navigateToGitHub).toHaveBeenCalledExactlyOnceWith('https://github.com/login/oauth/authorize?state=opaque'));
    expect(apiMock).toHaveBeenCalledWith('/account/github/link', { method: 'POST', body: JSON.stringify({ password: 'correct' }) });
    expect(input).toHaveValue('');
    expect(document.body).not.toHaveTextContent('private');
  });

  it('shows a GitHub identity on an account without a password and handles a non-Error link failure', async () => {
    apiMock.mockResolvedValueOnce({ linked: false, enabled: false, passwordLogin: false, githubEnabled: true, githubLinked: true });
    const first = renderSignIn();
    expect(await screen.findByRole('heading', { name: 'GitHub sign-in' })).toBeInTheDocument();
    expect(screen.getByText('Connected')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Connect GitHub account' })).not.toBeInTheDocument();
    first.unmount();
    apiMock.mockReset().mockResolvedValueOnce({ ...passwordAccount, githubEnabled: true, githubLinked: false }).mockRejectedValueOnce(null);
    renderSignIn();
    const connect = await screen.findByRole('button', { name: 'Connect GitHub account' });
    fireEvent.change(screen.getByLabelText(/Password to connect GitHub/), { target: { value: 'correct' } });
    fireEvent.click(connect);
    expect(await screen.findByText('Unable to connect GitHub')).toBeInTheDocument();
  });
});
