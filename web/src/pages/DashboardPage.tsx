import { Badge, Button, Card, Grid, Group, SimpleGrid, Skeleton, Stack, Text, ThemeIcon, Title } from '@mantine/core';
import { IconArrowRight, IconBuilding, IconChevronRight, IconFolder, IconTerminal2, IconUsersGroup } from '@tabler/icons-react';
import { useCallback } from 'react';
import { Link } from 'react-router-dom';
import { apiCollection } from '../collections';
import { useAuth } from '../auth';
import { AsyncError } from '../components/AsyncState';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { Organization, Project, Team } from '../types';

export function DashboardPage() {
  const { user } = useAuth();
  const load = useCallback(async () => {
    const [projects, organizations, teams] = await Promise.all([
      apiCollection<Project>('/projects', 'projects'),
      apiCollection<Organization>('/organizations', 'organizations'),
      apiCollection<Team>('/teams', 'teams'),
    ]);
    return { projects, organizations, teams };
  }, []);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load the dashboard');
  const cards = [
    { label: 'Accessible projects', value: loading ? undefined : data?.projects.length ?? 0, icon: IconFolder, color: 'violet' },
    { label: 'Organizations', value: loading ? undefined : data?.organizations.length ?? 0, icon: IconBuilding, color: 'cyan' },
    { label: 'Teams', value: loading ? undefined : data?.teams.length ?? 0, icon: IconUsersGroup, color: 'teal' },
  ];
  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <div>
        <Badge variant="light" color="violet" mb="sm">Workspace</Badge>
        <Title order={1}>Good to see you, {user?.displayName.split(' ')[0]}.</Title>
      </div>
      <SimpleGrid cols={{ base: 1, sm: 3 }}>
        {cards.map(({ label, value, icon: Icon, color }) => (
          <Card key={label} withBorder radius="lg" p="lg" className="metric-card">
            <Group justify="space-between">
              <div><Text c="dimmed" size="sm">{label}</Text>{value === undefined ? <Skeleton h={38} w={60} mt={6} /> : <Text fz={32} fw={750}>{value}</Text>}</div>
              <ThemeIcon variant="light" color={color} size={46} radius="md"><Icon size={24} /></ThemeIcon>
            </Group>
          </Card>
        ))}
      </SimpleGrid>
      {error && <AsyncError title="Dashboard unavailable" detail={error} onRetry={() => void reload()} />}
      <Grid>
        <Grid.Col span={{ base: 12, md: 8 }}>
          <Card withBorder radius="lg" p="xl" h="100%">
            <Group justify="space-between" mb="lg"><Title order={3}>Your projects</Title><Button component={Link} to="/projects" variant="subtle" rightSection={<IconArrowRight size={16} />}>View all</Button></Group>
            <Stack gap="xs">
              {data?.projects.slice(0, 5).map((project) => (
                <Link key={project.id} to={`/projects/${project.id}`} className="project-row-link"><Group justify="space-between" className="project-row"><Group><ThemeIcon variant="light" color="violet"><IconTerminal2 size={17} /></ThemeIcon><div><Text fw={600}>{project.name}</Text><Text size="xs" c="dimmed">{data.organizations.find((organization) => organization.id === project.organizationId)?.name ?? 'Organization'}</Text></div></Group><Group gap="xs"><Badge variant="light" color={project.currentRole === 'owner' ? 'violet' : 'gray'}>{project.currentRole}</Badge><IconChevronRight size={16} /></Group></Group></Link>
              ))}
              {!loading && !error && (data?.projects.length ?? 0) === 0 && <Text c="dimmed" py="xl" ta="center">No projects yet. Create the first one from Projects.</Text>}
            </Stack>
          </Card>
        </Grid.Col>
        <Grid.Col span={{ base: 12, md: 4 }}>
          <Card radius="lg" p="xl" className="cli-card" h="100%">
            <ThemeIcon variant="white" color="dark" mb="lg"><IconTerminal2 size={20} /></ThemeIcon>
            <Title order={3} c="white">Work from your terminal</Title>
            <Text component="pre" className="command-block">s2d login</Text>
          </Card>
        </Grid.Col>
      </Grid>
    </Stack>
  );
}
