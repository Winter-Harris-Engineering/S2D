import { Center, Loader } from '@mantine/core';
import { createContext, type ReactNode, useContext, useEffect, useMemo, useState } from 'react';
import { api, jsonBody } from './api';
import type { User } from './types';

interface IdentityInput {
  setupToken: string;
  displayName: string;
  email: string;
  password: string;
}

interface AuthValue {
  user: User | null;
  setupRequired: boolean;
  login(email: string, password: string): Promise<void>;
  bootstrap(input: IdentityInput): Promise<void>;
  logout(): Promise<void>;
  refresh(): Promise<void>;
}

const AuthContext = createContext<AuthValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [loading, setLoading] = useState(true);
  const [setupRequired, setSetupRequired] = useState(false);
  const [user, setUser] = useState<User | null>(null);

  useEffect(() => {
    void (async () => {
      try {
        const setup = await api<{ setupRequired: boolean }>('/setup');
        setSetupRequired(setup.setupRequired);
        if (!setup.setupRequired) {
          const me = await api<{ user: User }>('/me').catch(() => null);
          setUser(me?.user ?? null);
        }
      } finally {
        setLoading(false);
      }
    })();
  }, []);

  const value = useMemo<AuthValue>(
    () => ({
      user,
      setupRequired,
      async login(email, password) {
        const response = await api<{ user: User }>('/auth/login', { method: 'POST', ...jsonBody({ email, password }) });
        setUser(response.user);
      },
      async bootstrap(input) {
        const response = await api<{ user: User }>('/setup', { method: 'POST', ...jsonBody(input) });
        setSetupRequired(false);
        setUser(response.user);
      },
      async logout() {
        await api('/auth/logout', { method: 'POST' });
        setUser(null);
      },
      async refresh() {
        const response = await api<{ user: User }>('/me');
        setUser(response.user);
      },
    }),
    [setupRequired, user],
  );

  if (loading) {
    return (
      <Center h="100vh">
        <Loader color="violet" />
      </Center>
    );
  }
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) throw new Error('useAuth must be used inside AuthProvider');
  return value;
}
