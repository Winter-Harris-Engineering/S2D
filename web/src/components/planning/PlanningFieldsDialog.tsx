import { ActionIcon, Alert, Badge, Button, Card, ColorInput, Group, Modal, Stack, Text, Textarea, TextInput, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconCheck, IconTrash } from '@tabler/icons-react';
import { useEffect, useState } from 'react';
import { api, jsonBody } from '../../api';
import type { ProjectLabel, ProjectMilestone } from '../../extendedTypes';

export function PlanningFieldsDialog({ opened, projectID, labels, milestones, onClose, onChanged }: {
  opened: boolean;
  projectID: string;
  labels: ProjectLabel[];
  milestones: ProjectMilestone[];
  onClose(): void;
  onChanged(): Promise<void>;
}) {
  const [labelName, setLabelName] = useState('');
  const [labelColor, setLabelColor] = useState('#7950f2');
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [dueAt, setDueAt] = useState('');
  const [error, setError] = useState('');

  useEffect(() => {
    if (!opened) return;
    setLabelName('');
    setTitle('');
    setDescription('');
    setDueAt('');
    setError('');
  }, [opened]);

  const run = async (action: () => Promise<void>, message: string) => {
    setError('');
    try {
      await action();
      notifications.show({ color: 'teal', message });
      await onChanged();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to update planning fields');
    }
  };

  const createLabel = () => run(async () => {
    await api(`/projects/${projectID}/labels`, { method: 'POST', ...jsonBody({ name: labelName, color: labelColor }) });
    setLabelName('');
  }, 'Label created');

  const createMilestone = () => run(async () => {
    await api(`/projects/${projectID}/milestones`, { method: 'POST', ...jsonBody({ title, description, dueAt: dueAt ? new Date(`${dueAt}T12:00:00Z`).toISOString() : '' }) });
    setTitle('');
    setDescription('');
    setDueAt('');
  }, 'Milestone created');

  return <Modal opened={opened} onClose={onClose} title="Planning fields" centered size="lg">
    <Stack gap="xl">
      {error && <Alert color="red">{error}</Alert>}
      <section>
        <Title order={3} size="h4" mb="md">Labels</Title>
        <Group align="end"><TextInput label="Label name" flex={1} value={labelName} onChange={(event) => setLabelName(event.currentTarget.value)} /><ColorInput label="Color" w={150} value={labelColor} onChange={setLabelColor} /><Button disabled={!labelName.trim()} onClick={() => void createLabel()}>Add label</Button></Group>
        <Stack mt="md" gap="xs">{labels.map((label) => <Card key={label.id} withBorder p="sm"><Group justify="space-between"><Badge color={label.color} variant="filled">{label.name}</Badge><ActionIcon color="red" variant="subtle" aria-label={`Delete ${label.name} label`} onClick={() => void run(() => api(`/projects/${projectID}/labels/${label.id}`, { method: 'DELETE' }), 'Label deleted')}><IconTrash size={16} /></ActionIcon></Group></Card>)}{labels.length === 0 && <Text size="sm" c="dimmed">No labels yet.</Text>}</Stack>
      </section>
      <section>
        <Title order={3} size="h4" mb="md">Milestones</Title>
        <Stack><TextInput label="Milestone title" value={title} onChange={(event) => setTitle(event.currentTarget.value)} /><Textarea label="Description" minRows={2} value={description} onChange={(event) => setDescription(event.currentTarget.value)} /><TextInput label="Due date" type="date" value={dueAt} onChange={(event) => setDueAt(event.currentTarget.value)} /><Button disabled={!title.trim()} onClick={() => void createMilestone()}>Add milestone</Button></Stack>
        <Stack mt="md" gap="xs">{milestones.map((milestone) => <Card key={milestone.id} withBorder p="sm"><Group justify="space-between" align="start"><div><Group gap="xs"><Text fw={650}>{milestone.title}</Text>{milestone.closed && <Badge color="gray">Closed</Badge>}</Group>{milestone.dueAt && <Text size="xs" c="dimmed">Due {new Date(milestone.dueAt).toLocaleDateString()}</Text>}</div><Group gap="xs">{!milestone.closed && <ActionIcon color="teal" variant="subtle" aria-label={`Close ${milestone.title} milestone`} onClick={() => void run(() => api(`/projects/${projectID}/milestones/${milestone.id}`, { method: 'PATCH', ...jsonBody({ title: milestone.title, description: milestone.description, dueAt: milestone.dueAt ?? '', closed: true }) }), 'Milestone closed')}><IconCheck size={16} /></ActionIcon>}<ActionIcon color="red" variant="subtle" aria-label={`Delete ${milestone.title} milestone`} onClick={() => void run(() => api(`/projects/${projectID}/milestones/${milestone.id}`, { method: 'DELETE' }), 'Milestone deleted')}><IconTrash size={16} /></ActionIcon></Group></Group></Card>)}{milestones.length === 0 && <Text size="sm" c="dimmed">No milestones yet.</Text>}</Stack>
      </section>
    </Stack>
  </Modal>;
}
