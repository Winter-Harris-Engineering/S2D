import { Alert, Button, Divider, Group, Modal, Select, Stack, Text, Textarea, TextInput, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { useEffect, useState } from 'react';
import { api, jsonBody } from '../../api';
import type { Project, ProjectMember } from '../../types';

export function ProjectSettingsDialog({ opened, project, members, onClose, onSaved, onDeleted }: {
  opened: boolean;
  project: Project;
  members: ProjectMember[];
  onClose(): void;
  onSaved(): Promise<void>;
  onDeleted(): void;
}) {
  const [name, setName] = useState(project.name);
  const [description, setDescription] = useState(project.description);
  const [ownerID, setOwnerID] = useState<string | null>(project.ownerId);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!opened) return;
    setName(project.name);
    setDescription(project.description);
    setOwnerID(project.ownerId);
    setError('');
  }, [opened, project.description, project.name, project.ownerId]);

  const run = async (action: () => Promise<void>, message: string) => {
    setError('');
    try {
      await action();
      notifications.show({ color: 'teal', message });
      await onSaved();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to update project settings');
    }
  };

  const save = () => run(() => api(`/projects/${project.id}`, { method: 'PATCH', ...jsonBody({ name, description }) }), 'Project settings updated');
  const transfer = () => run(() => api(`/projects/${project.id}/owner/${ownerID!}`, { method: 'PUT' }), 'Project ownership transferred');
  const remove = async () => {
    if (!window.confirm(`Delete ${project.name}? This permanently removes its issues and access grants.`)) return;
    setError('');
    try {
      await api(`/projects/${project.id}`, { method: 'DELETE' });
      notifications.show({ color: 'teal', message: 'Project deleted' });
      onDeleted();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to delete project');
    }
  };

  return <Modal opened={opened} onClose={onClose} title="Project settings" centered>
    <Stack>
      {error && <Alert color="red">{error}</Alert>}
      <TextInput label="Name" required value={name} onChange={(event) => setName(event.currentTarget.value)} />
      <Textarea label="Description" minRows={4} value={description} onChange={(event) => setDescription(event.currentTarget.value)} />
      <Group justify="flex-end"><Button disabled={!name.trim()} onClick={() => void save()}>Save settings</Button></Group>
      <Divider />
      <Title order={3} size="h4">Ownership</Title>
      <Text size="sm" c="dimmed">The previous owner remains an editor after transfer.</Text>
      <Select label="Project owner" searchable data={members.map((member) => ({ value: member.user.id, label: `${member.user.displayName} · ${member.user.email}` }))} value={ownerID} onChange={setOwnerID} />
      <Button variant="light" disabled={!ownerID || ownerID === project.ownerId} onClick={() => void transfer()}>Transfer ownership</Button>
      <Divider />
      <Title order={3} size="h4" c="red">Danger zone</Title>
      <Text size="sm" c="dimmed">Deleting a project permanently removes its issues, comments, milestones, labels, and access grants.</Text>
      <Button color="red" variant="outline" onClick={() => void remove()}>Delete project</Button>
    </Stack>
  </Modal>;
}
