import { ActionIcon, Alert, Badge, Button, Card, Divider, Group, Modal, Select, SimpleGrid, Skeleton, Stack, Text, Textarea, TextInput, ThemeIcon, Title } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { notifications } from '@mantine/notifications';
import { IconArrowRight, IconFolderPlus, IconSettings, IconTerminal2 } from '@tabler/icons-react';
import { useCallback, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, jsonBody } from '../api';
import { useAuth } from '../auth';
import { apiCollection } from '../collections';
import { AsyncError } from '../components/AsyncState';
import { ProjectMembersDialog } from '../components/management/ProjectMembersDialog';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { Organization, Project } from '../types';

export function ProjectsPage() {
  const { user } = useAuth();
  const [opened, modal] = useDisclosure(false);
  const [manage, setManage] = useState<Project | null>(null);
  const [form, setForm] = useState({ name: '', description: '', organizationId: '' });
  const [formError, setFormError] = useState('');
  const load = useCallback(async () => {
    const [projects, organizations] = await Promise.all([apiCollection<Project>('/projects', 'projects'), apiCollection<Organization>('/organizations', 'organizations')]);
    return { projects, organizations };
  }, []);
  const { data, loading, error, reload } = useAsyncResource(load, 'Unable to load projects');
  const projects = data?.projects ?? [];
  const organizations = data?.organizations ?? [];
  const create = async () => {
    setFormError('');
    try {
      await api('/projects', { method: 'POST', ...jsonBody(form) });
      setForm({ name: '', description: '', organizationId: '' }); modal.close(); await reload();
      notifications.show({ color: 'teal', message: 'Project created' });
    } catch (cause) { setFormError(cause instanceof Error ? cause.message : 'Unable to create project'); }
  };
  return (
    <Stack gap="xl" maw={1180} mx="auto">
      <Group justify="space-between" align="end"><Title order={1}>Projects</Title><Button leftSection={<IconFolderPlus size={18} />} onClick={modal.open} disabled={organizations.length === 0}>New project</Button></Group>
      {error && <AsyncError title="Projects unavailable" detail={error} onRetry={() => void reload()} />}
      {!loading && !error && organizations.length === 0 && <Alert color="violet" title="Organization required">Ask an administrator to add you directly to an organization or to one of its teams before creating a project.</Alert>}
      {loading && !data ? <Skeleton h={280} radius="lg" /> : projects.length === 0 && !error ? <Card withBorder radius="lg" p={50} ta="center"><ThemeIcon mx="auto" size={54} variant="light"><IconTerminal2 size={27} /></ThemeIcon><Title order={3} mt="md">Your project list is clear</Title><Text c="dimmed" mt="xs">Create a project to begin organizing your team’s work.</Text></Card> :
        <SimpleGrid cols={{ base: 1, md: 2, lg: 3 }}>{projects.map((project) => <Card key={project.id} withBorder radius="lg" p="lg" className="project-card"><Group justify="space-between"><ThemeIcon variant="light" color="violet"><IconTerminal2 size={18} /></ThemeIcon><Badge variant="light">{project.currentRole}</Badge></Group><Title order={3} mt="lg">{project.name}</Title><Text size="xs" c="dimmed" mt={4}>{organizations.find((org) => org.id === project.organizationId)?.name ?? 'Organization'}</Text><Text size="sm" c="dimmed" mt="md" lineClamp={2} mih={42}>{project.description || 'No description yet.'}</Text><Divider my="md" /><Group justify="space-between"><Button component={Link} to={`/projects/${project.id}`} variant="light" size="xs" rightSection={<IconArrowRight size={14} />}>Open board</Button>{(project.currentRole === 'owner' || user?.role === 'admin') && <ActionIcon variant="subtle" aria-label={`Manage ${project.name}`} onClick={() => setManage(project)}><IconSettings size={18} /></ActionIcon>}</Group></Card>)}</SimpleGrid>}
      <Modal opened={opened} onClose={modal.close} title="Create a project" centered>
        <Stack>
          {formError && <Alert color="red">{formError}</Alert>}
          <TextInput label="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.currentTarget.value })} />
          <Select label="Organization" required data={organizations.map((org) => ({ value: org.id, label: org.name }))} value={form.organizationId || null} onChange={(value) => setForm({ ...form, organizationId: value ?? '' })} />
          <Textarea label="Description" minRows={3} value={form.description} onChange={(e) => setForm({ ...form, description: e.currentTarget.value })} />
          <Button onClick={() => void create()} disabled={!form.name.trim() || !form.organizationId}>Create project</Button>
        </Stack>
      </Modal>
      <ProjectMembersDialog project={manage} onClose={() => setManage(null)} />
    </Stack>
  );
}
