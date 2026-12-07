import { MantineProvider } from '@mantine/core';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { MicrosoftSignIn } from './MicrosoftSignIn';

vi.mock('../api', () => ({ api: vi.fn() }));
const apiMock = vi.mocked(api);

function renderSignIn(path = '/login', returnTo = '/projects/project-1/issues/3?view=list&search=a+b') {
  return render(<MantineProvider><MemoryRouter initialEntries={[path]}><MicrosoftSignIn returnTo={returnTo} /></MemoryRouter></MantineProvider>);
}

describe('MicrosoftSignIn', () => {
  beforeEach(() => apiMock.mockReset().mockResolvedValue({ enabled: true }));

  it('loads availability and preserves the encoded return route in a same-origin sign-in link', async () => {
    let resolve!: (value: { enabled: boolean }) => void;
    apiMock.mockReturnValueOnce(new Promise<{ enabled: boolean }>((done) => { resolve = done; }));
    renderSignIn();
    expect(screen.getByRole('status')).toHaveTextContent('Checking sign-in methods…');
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
    await act(async () => resolve({ enabled: true }));
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    const link = screen.getByRole('link', { name: 'Sign in with Microsoft' });
    expect(link).toHaveAttribute('href', '/api/v1/auth/entra/start?returnTo=%2Fprojects%2Fproject-1%2Fissues%2F3%3Fview%3Dlist%26search%3Da%2Bb');
    link.focus();
    expect(link).toHaveFocus();
    expect(apiMock).toHaveBeenCalledExactlyOnceWith('/auth/sso');
  });

  it('omits the sign-in link when SSO is disabled', async () => {
    apiMock.mockResolvedValue({ enabled: false });
    renderSignIn();
    await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument());
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('shows GitHub sign-in and a safe GitHub callback error', async () => {
    apiMock.mockResolvedValue({ enabled: false, githubEnabled: true });
    renderSignIn('/login?githubError=profile&error_description=private');
    const link = await screen.findByRole('link', { name: 'Sign in with GitHub' });
    expect(link).toHaveAttribute('href', '/api/v1/auth/github/start?returnTo=%2Fprojects%2Fproject-1%2Fissues%2F3%3Fview%3Dlist%26search%3Da%2Bb');
    expect(screen.queryByRole('link', { name: 'Sign in with Microsoft' })).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('verified primary email');
    expect(document.body).not.toHaveTextContent('private');
  });

  it.each([
    [new Error('SSO status offline'), 'SSO status offline'],
    [null, 'Sign-in methods are unavailable'],
  ])('offers a working retry when availability fails (%s)', async (failure, message) => {
    apiMock.mockRejectedValueOnce(failure);
    renderSignIn();
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('link', { name: 'Sign in with Microsoft' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(apiMock).toHaveBeenCalledTimes(2);
  });

  it.each([
    ['unavailable', 'Try again or use your existing password account'],
    ['configuration', 'check the cloud, tenant, application, and client secret'],
    ['expired', 'Start Microsoft sign-in again'],
    ['denied', 'Check your application assignment'],
    ['identity', 'could not be verified'],
    ['profile', 'Microsoft did not supply a valid name and email'],
    ['conflict', 'Sign in with your existing S2D account, then connect Microsoft from Account'],
    ['unknown-provider-code', 'Microsoft sign-in failed. Start again.'],
    ['__proto__', 'Microsoft sign-in failed. Start again.'],
    ['constructor', 'Microsoft sign-in failed. Start again.'],
    ['toString', 'Microsoft sign-in failed. Start again.'],
  ])('shows a safe, actionable %s callback failure and offers a new sign-in', async (code, message) => {
    renderSignIn(`/login?ssoError=${code}&error_description=private-provider-detail`);
    expect(screen.getByRole('alert')).toHaveTextContent(message);
    expect(await screen.findByRole('link', { name: 'Sign in with Microsoft' })).toBeInTheDocument();
    expect(document.body).not.toHaveTextContent('private-provider-detail');
  });

  it('keeps a callback failure visible while recovering an availability failure', async () => {
    apiMock.mockRejectedValueOnce(new Error('Status offline'));
    renderSignIn('/login?ssoError=expired');
    expect(await screen.findByText('Status offline')).toBeInTheDocument();
    expect(screen.getByText(/This sign-in expired/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('link', { name: 'Sign in with Microsoft' })).toBeInTheDocument();
    expect(screen.queryByText('Status offline')).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('This sign-in expired');
  });
});
