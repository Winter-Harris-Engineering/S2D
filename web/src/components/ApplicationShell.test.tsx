import { MantineProvider } from '@mantine/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useAuth } from '../auth';
import { ApplicationShell } from './ApplicationShell';

const logout = vi.fn();
const setColorScheme = vi.hoisted(() => vi.fn());
let role: 'admin' | 'user' = 'admin';
vi.mock('../auth', () => ({ useAuth: vi.fn() }));
vi.mock('@mantine/core', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@mantine/core')>();
  const AppShell = ({ children }: { children: React.ReactNode }) => <div>{children}</div>;
  AppShell.Header = ({ children }: { children: React.ReactNode }) => <header>{children}</header>;
  AppShell.Navbar = ({ children }: { children: React.ReactNode }) => <nav>{children}</nav>;
  AppShell.Main = ({ children, id, tabIndex }: { children: React.ReactNode; id?: string; tabIndex?: number }) => <main id={id} tabIndex={tabIndex}>{children}</main>;
  const Menu = ({ children }: { children: React.ReactNode }) => <div>{children}</div>;
  Menu.Target = ({ children }: { children: React.ReactNode }) => <>{children}</>;
  Menu.Dropdown = ({ children }: { children: React.ReactNode }) => <div>{children}</div>;
  Menu.Label = ({ children }: { children: React.ReactNode }) => <span>{children}</span>;
  Menu.Item = ({ children, onClick }: { children: React.ReactNode; onClick?(): void }) => <button onClick={onClick}>{children}</button>;
  return {
    ...actual,
    AppShell,
    Burger: ({ onClick }: { onClick(): void }) => <button aria-label="Menu" onClick={onClick}>Menu</button>,
    Menu,
    NavLink: ({ label, to, onClick }: { label: string; to: string; onClick(): void }) => <a href={to} onClick={onClick}>{label}</a>,
    useComputedColorScheme: () => 'light',
    useMantineColorScheme: () => ({ setColorScheme }),
  };
});
const useAuthMock = vi.mocked(useAuth);

describe('ApplicationShell', () => {
  beforeEach(() => { role = 'admin'; logout.mockReset(); setColorScheme.mockReset(); useAuthMock.mockImplementation(() => ({ user: { displayName: 'Alex', email: 'alex@example.com', role }, logout }) as never); });

  it('renders navigation, toggles appearance and signs out', async () => {
    render(<MantineProvider><MemoryRouter initialEntries={['/projects']}><ApplicationShell><div>Workspace content</div></ApplicationShell></MemoryRouter></MantineProvider>);
    expect(screen.getByText('Workspace content')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Skip to main content' })).toHaveAttribute('href', '#main-content');
    expect(screen.getByRole('main')).toHaveAttribute('id', 'main-content');
    expect(screen.getByRole('button', { name: 'Alex account menu' })).toBeInTheDocument();
    expect(screen.getByText('Administration')).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Toggle color scheme'));
    expect(setColorScheme).toHaveBeenCalledWith('dark');
    fireEvent.click(screen.getByText('Sign out'));
    await waitFor(() => expect(logout).toHaveBeenCalledOnce());
    fireEvent.click(screen.getByText('Overview'));
  });

  it('hides administration from ordinary users', () => {
    role = 'user';
    render(<MantineProvider><MemoryRouter><ApplicationShell><span>Content</span></ApplicationShell></MemoryRouter></MantineProvider>);
    expect(screen.queryByText('Administration')).not.toBeInTheDocument();
  });
});
