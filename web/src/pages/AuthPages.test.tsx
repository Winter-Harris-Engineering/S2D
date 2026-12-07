import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useAuth } from '../auth';
import { api } from '../api';
import { LoginPage, SetupPage } from './AuthPages';

const bootstrap = vi.fn();
const login = vi.fn();
vi.mock('../auth', () => ({ useAuth: vi.fn() }));
vi.mock('../api', () => ({ api: vi.fn() }));
const useAuthMock = vi.mocked(useAuth);

function Location() { return <span data-testid="location">{useLocation().pathname}</span>; }
function renderLogin(returnTo = '/projects') {
  return render(<MantineProvider><MemoryRouter initialEntries={['/login']}><LoginPage returnTo={returnTo} /><Location /></MemoryRouter></MantineProvider>);
}

describe('authentication pages', () => {
  beforeEach(() => { bootstrap.mockReset(); login.mockReset(); vi.mocked(api).mockReset().mockResolvedValue({ enabled: false }); useAuthMock.mockReturnValue({ bootstrap, login } as never); });

  it('validates and completes breakglass setup', async () => {
    render(<MantineProvider><MemoryRouter><SetupPage /></MemoryRouter></MantineProvider>);
    fireEvent.click(screen.getByRole('button', { name: 'Initialize s2d' }));
    expect(await screen.findByText('Enter your name')).toBeInTheDocument();
    expect(screen.getByText('Enter the setup token from the server log')).toBeInTheDocument();
    expect(bootstrap).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('Setup token'), { target: { value: 'token-from-log' } });
    fireEvent.change(screen.getByLabelText('Display name'), { target: { value: 'Alex Admin' } });
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'alex@example.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'long-password' } });
    fireEvent.change(screen.getByLabelText('Confirm password'), { target: { value: 'long-password' } });
    fireEvent.click(screen.getByRole('button', { name: 'Initialize s2d' }));
    await waitFor(() => expect(bootstrap).toHaveBeenCalledWith({ setupToken: 'token-from-log', displayName: 'Alex Admin', email: 'alex@example.com', password: 'long-password' }));
  });

  it('shows setup and login failures', async () => {
    bootstrap.mockRejectedValue('no setup');
    const setup = render(<MantineProvider><MemoryRouter><SetupPage /></MemoryRouter></MantineProvider>);
    for (const [label, value] of [['Setup token', 'token-from-log'], ['Display name', 'Alex'], ['Email', 'alex@example.com'], ['Password', 'long-password'], ['Confirm password', 'long-password']]) fireEvent.change(screen.getByLabelText(label), { target: { value } });
    fireEvent.click(screen.getByRole('button', { name: 'Initialize s2d' }));
    expect(await screen.findByText('Setup failed')).toBeInTheDocument();
    setup.unmount();
    login.mockRejectedValue(new Error('Bad credentials'));
    renderLogin();
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'alex@example.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'wrong' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Bad credentials')).toBeInTheDocument();
  });

  it('signs in and normalizes the login return route', async () => {
    renderLogin('/login');
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'alex@example.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/'));
    expect(login).toHaveBeenCalledWith('alex@example.com', 'secret');
  });

  it.each(['enabled', 'disabled', 'unavailable'])('retains password sign-in when Microsoft sign-in is %s', async (state) => {
    if (state === 'unavailable') vi.mocked(api).mockRejectedValue(new Error('SSO offline'));
    else vi.mocked(api).mockResolvedValue({ enabled: state === 'enabled' });
    renderLogin('/projects');
    await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument());
    expect(Boolean(screen.queryByRole('link', { name: 'Sign in with Microsoft' }))).toBe(state === 'enabled');
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'existing@example.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'existing-password' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(screen.getByTestId('location')).toHaveTextContent('/projects'));
    expect(login).toHaveBeenCalledExactlyOnceWith('existing@example.com', 'existing-password');
  });
});
