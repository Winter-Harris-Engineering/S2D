import {
  ActionIcon,
  AppShell,
  Avatar,
  Burger,
  Button,
  Group,
  Menu,
  NavLink,
  Stack,
  Text,
  Title,
  useComputedColorScheme,
  useMantineColorScheme,
} from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { IconBuilding, IconBuildingSkyscraper, IconLayoutDashboard, IconLogout, IconMoon, IconSun, IconTerminal2, IconUserCog, IconUsersGroup } from '@tabler/icons-react';
import type { ReactNode } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { useAuth } from '../auth';

export function ApplicationShell({ children }: { children: ReactNode }) {
  const [opened, { toggle, close }] = useDisclosure();
  const auth = useAuth();
  const location = useLocation();
  const colorScheme = useComputedColorScheme('light');
  const { setColorScheme } = useMantineColorScheme();
  const links = [
    { label: 'Overview', to: '/', icon: IconLayoutDashboard },
    { label: 'Organizations', to: '/organizations', icon: IconBuilding },
    { label: 'Teams', to: '/teams', icon: IconUsersGroup },
    { label: 'Projects', to: '/projects', icon: IconTerminal2 },
    ...(auth.user?.role === 'admin' ? [{ label: 'Administration', to: '/admin', icon: IconBuildingSkyscraper }] : []),
  ];

  return (
    <>
    <a className="skip-link" href="#main-content">Skip to main content</a>
    <AppShell
      header={{ height: 68 }}
      navbar={{ width: 248, breakpoint: 'sm', collapsed: { mobile: !opened } }}
      padding={{ base: 'md', md: 'xl' }}
    >
      <AppShell.Header px={{ base: 'md', md: 'xl' }}>
        <Group h="100%" justify="space-between">
          <Group gap="sm">
            <Burger opened={opened} onClick={toggle} hiddenFrom="sm" size="sm" aria-label="Toggle navigation" />
            <div className="brand-mark">S</div>
            <Title order={3} className="brand-title">s2d</Title>
          </Group>
          <Group gap="sm">
            <ActionIcon variant="subtle" color="gray" aria-label="Toggle color scheme" onClick={() => setColorScheme(colorScheme === 'dark' ? 'light' : 'dark')}>
              {colorScheme === 'dark' ? <IconSun size={19} /> : <IconMoon size={19} />}
            </ActionIcon>
            <Menu position="bottom-end" shadow="md">
              <Menu.Target>
                <Button variant="subtle" color="gray" px="xs" aria-label={`${auth.user?.displayName ?? 'User'} account menu`} leftSection={<Avatar size={30} radius="xl" color="violet">{auth.user?.displayName.slice(0, 1)}</Avatar>}>
                  <Text visibleFrom="sm" size="sm" fw={600}>{auth.user?.displayName}</Text>
                </Button>
              </Menu.Target>
              <Menu.Dropdown>
                <Menu.Label>{auth.user?.email}</Menu.Label>
                <Menu.Item component={Link} to="/account" leftSection={<IconUserCog size={16} />}>Account settings</Menu.Item>
                <Menu.Item color="red" leftSection={<IconLogout size={16} />} onClick={() => void auth.logout()}>Sign out</Menu.Item>
              </Menu.Dropdown>
            </Menu>
          </Group>
        </Group>
      </AppShell.Header>
      <AppShell.Navbar p="md">
        <Stack gap={4}>
          {links.map(({ label, to, icon: Icon }) => (
            <NavLink key={to} component={Link} to={to} label={label} leftSection={<Icon size={19} />} active={to === '/' ? location.pathname === '/' : location.pathname.startsWith(to)} onClick={close} />
          ))}
        </Stack>
      </AppShell.Navbar>
      <AppShell.Main id="main-content" tabIndex={-1}>{children}</AppShell.Main>
    </AppShell>
    </>
  );
}
