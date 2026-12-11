import { MantineProvider } from '@mantine/core';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import App from './App';
import { AuthProvider } from './auth';

afterEach(() => vi.unstubAllGlobals());

it('routes a new deployment to breakglass setup', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ setupRequired: true }), { status: 200, headers: { 'Content-Type': 'application/json' } })));
  render(
    <MantineProvider>
      <MemoryRouter>
        <AuthProvider><App /></AuthProvider>
      </MemoryRouter>
    </MantineProvider>,
  );
  expect(await screen.findByRole('heading', { name: /create the breakglass administrator/i })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /initialize s2d/i })).toBeInTheDocument();
});

it('shows sign in after setup is complete without a session', async () => {
  const fetchMock = vi.fn()
    .mockResolvedValueOnce(new Response(JSON.stringify({ setupRequired: false }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    .mockResolvedValueOnce(new Response(JSON.stringify({ detail: 'authentication required' }), { status: 401, headers: { 'Content-Type': 'application/json' } }))
    .mockResolvedValueOnce(new Response(JSON.stringify({ enabled: false }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', fetchMock);
  render(
    <MantineProvider>
      <MemoryRouter>
        <AuthProvider><App /></AuthProvider>
      </MemoryRouter>
    </MantineProvider>,
  );
  expect(await screen.findByRole('heading', { name: /sign in to your workspace/i })).toBeInTheDocument();
  expect(fetchMock).toHaveBeenCalledWith('/api/v1/auth/sso', expect.anything());
});

it('returns to the same issue and comment after sign-in', async () => {
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    if (path === '/api/v1/setup') return new Response(JSON.stringify({ setupRequired: false }));
    if (path === '/api/v1/me') return new Response(JSON.stringify({ detail: 'authentication required' }), { status: 401 });
    return new Response(JSON.stringify({ enabled: true }));
  }));
  render(<MantineProvider><MemoryRouter initialEntries={['/projects/p/issues/3#comment-c1']}><AuthProvider><App /></AuthProvider></MemoryRouter></MantineProvider>);
  expect(await screen.findByRole('link', { name: 'Sign in with Microsoft' })).toHaveAttribute('href', '/api/v1/auth/entra/start?returnTo=%2Fprojects%2Fp%2Fissues%2F3%23comment-c1');
});

it('requires a session before loading SSO administration', async () => {
  const fetchMock = vi.fn(async (path: string) => {
    if (path === '/api/v1/setup') return new Response(JSON.stringify({ setupRequired: false }));
    if (path === '/api/v1/me') return new Response(JSON.stringify({ detail: 'authentication required' }), { status: 401 });
    if (path === '/api/v1/auth/sso') return new Response(JSON.stringify({ enabled: true }));
    throw new Error(`Unexpected request: ${path}`);
  });
  vi.stubGlobal('fetch', fetchMock);
  render(<MantineProvider><MemoryRouter initialEntries={['/admin/sso']}><AuthProvider><App /></AuthProvider></MemoryRouter></MantineProvider>);
  expect(await screen.findByRole('heading', { name: /sign in to your workspace/i })).toBeInTheDocument();
  expect(await screen.findByRole('link', { name: 'Sign in with Microsoft' })).toHaveAttribute('href', '/api/v1/auth/entra/start?returnTo=%2Fadmin%2Fsso');
  expect(screen.queryByRole('heading', { name: 'SSO Configuration' })).not.toBeInTheDocument();
  expect(fetchMock.mock.calls.map(([path]) => path)).toEqual(['/api/v1/setup', '/api/v1/me', '/api/v1/auth/sso']);
});
