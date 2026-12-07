import { ActionIcon, Alert, Avatar, Badge, Button, Divider, Group, Modal, MultiSelect, Select, Skeleton, Stack, Text, Textarea, TextInput, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconMessagePlus, IconTrash } from '@tabler/icons-react';
import { useCallback, useEffect, useState } from 'react';
import { api, jsonBody } from '../../api';
import { AsyncError } from '../AsyncState';
import { useAsyncResource } from '../../hooks/useAsyncResource';
import type { ProjectLabel, ProjectMilestone, WorkItemComment } from '../../extendedTypes';
import type { ProjectMember, WorkItem, WorkItemActivity, WorkItemPriority, WorkItemStatus } from '../../types';

const statuses: Array<{ value: WorkItemStatus; label: string }> = [
  { value: 'backlog', label: 'Backlog' },
  { value: 'ready', label: 'Ready' },
  { value: 'in_progress', label: 'In progress' },
  { value: 'done', label: 'Done' },
];

const priorities: Array<{ value: WorkItemPriority; label: string }> = [
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
  { value: 'urgent', label: 'Urgent' },
];

export function WorkItemDialog({ opened, projectID, members, labels, milestones, currentUserID, isAdmin, item, canEdit, onClose, onSaved }: {
  opened: boolean;
  projectID: string;
  members: ProjectMember[];
  labels: ProjectLabel[];
  milestones: ProjectMilestone[];
  currentUserID: string;
  isAdmin: boolean;
  item?: WorkItem;
  canEdit: boolean;
  onClose(): void;
  onSaved(): Promise<void>;
}) {
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [acceptanceNotes, setAcceptanceNotes] = useState('');
  const [status, setStatus] = useState<WorkItemStatus>('backlog');
  const [priority, setPriority] = useState<WorkItemPriority>('medium');
  const [assigneeID, setAssigneeID] = useState<string | null>(null);
  const [milestoneID, setMilestoneID] = useState<string | null>(null);
  const [labelIDs, setLabelIDs] = useState<string[]>([]);
  const [dueAt, setDueAt] = useState('');
  const [comment, setComment] = useState('');
  const [error, setError] = useState('');
  const loadHistory = useCallback(async () => {
    const [activity, comments] = await Promise.all([
      api<{ activity: WorkItemActivity[] }>(`/projects/${projectID}/work-items/${item!.id}/activity`),
      api<{ comments: WorkItemComment[] }>(`/projects/${projectID}/work-items/${item!.id}/comments`),
    ]);
    return { activity: activity.activity, comments: comments.comments };
  }, [item, projectID]);
  const history = useAsyncResource(loadHistory, 'Unable to load issue discussion', Boolean(opened && item));

  useEffect(() => {
    if (!opened) return;
    setTitle(item?.title ?? '');
    setDescription(item?.description ?? '');
    setAcceptanceNotes(item?.acceptanceNotes ?? '');
    setStatus(item?.status ?? 'backlog');
    setPriority(item?.priority ?? 'medium');
    setAssigneeID(item?.assigneeId ?? null);
    setMilestoneID(item?.milestoneId ?? null);
    setLabelIDs(item?.labels?.map((label) => label.id) ?? []);
    setDueAt(item?.dueAt?.slice(0, 10) ?? '');
    setComment('');
    setError('');
  }, [item, opened]);

  const save = async () => {
    setError('');
    try {
      const payload = { title, description, acceptanceNotes, status, priority, assigneeId: assigneeID ?? '', milestoneId: milestoneID ?? '', labelIds: labelIDs, dueAt: dueAt ? new Date(`${dueAt}T12:00:00Z`).toISOString() : '' };
      await api(item ? `/projects/${projectID}/work-items/${item.id}` : `/projects/${projectID}/work-items`, { method: item ? 'PATCH' : 'POST', ...jsonBody(payload) });
      notifications.show({ color: 'teal', message: item ? `Issue #${item.number} updated` : 'Issue created' });
      await onSaved();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to save issue');
    }
  };

  const addComment = async () => {
    setError('');
    try {
      await api(`/projects/${projectID}/work-items/${item!.id}/comments`, { method: 'POST', ...jsonBody({ body: comment }) });
      setComment('');
      await history.reload();
      notifications.show({ color: 'teal', message: 'Comment added' });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to add comment');
    }
  };

  const removeComment = async (commentID: string) => {
    setError('');
    try {
      await api(`/projects/${projectID}/work-items/${item!.id}/comments/${commentID}`, { method: 'DELETE' });
      await history.reload();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to delete comment');
    }
  };

  return <Modal opened={opened} onClose={onClose} title={item ? `Issue #${item.number}` : 'New issue'} size="xl" centered>
    <Stack>
      {error && <Alert color="red">{error}</Alert>}
      <TextInput label="Title" required readOnly={!canEdit} data-autofocus value={title} onChange={(event) => setTitle(event.currentTarget.value)} />
      <Textarea label="Description" minRows={4} autosize maxRows={12} readOnly={!canEdit} placeholder="Describe the context and intended outcome." value={description} onChange={(event) => setDescription(event.currentTarget.value)} />
      <Textarea label="Acceptance notes" minRows={3} autosize maxRows={10} readOnly={!canEdit} placeholder="State how the team will know this work is complete." value={acceptanceNotes} onChange={(event) => setAcceptanceNotes(event.currentTarget.value)} />
      <Group grow align="start">
        <Select label="Status" readOnly={!canEdit} data={statuses} value={status} onChange={(value) => setStatus(value as WorkItemStatus)} />
        <Select label="Priority" readOnly={!canEdit} data={priorities} value={priority} onChange={(value) => setPriority(value as WorkItemPriority)} />
        <TextInput label="Due date" type="date" readOnly={!canEdit} value={dueAt} onChange={(event) => setDueAt(event.currentTarget.value)} />
      </Group>
      <Group grow align="start">
        <Select label="Assignee" readOnly={!canEdit} clearable searchable placeholder="Unassigned" data={members.map((member) => ({ value: member.user.id, label: `${member.user.displayName} · ${member.role}` }))} value={assigneeID} onChange={setAssigneeID} />
        <Select label="Milestone" readOnly={!canEdit} clearable searchable placeholder="No milestone" data={milestones.map((milestone) => ({ value: milestone.id, label: `${milestone.title}${milestone.closed ? ' · closed' : ''}` }))} value={milestoneID} onChange={setMilestoneID} />
      </Group>
      <MultiSelect label="Labels" readOnly={!canEdit} searchable data={labels.map((label) => ({ value: label.id, label: label.name }))} value={labelIDs} onChange={setLabelIDs} />
      {item?.labels?.length ? <Group gap="xs">{item.labels.map((label) => <Badge key={label.id} color={label.color} variant="filled">{label.name}</Badge>)}</Group> : null}
      {item && <>
        <Divider />
        <Title order={3} size="h4">Discussion</Title>
        {history.error && <AsyncError title="Discussion unavailable" detail={history.error} onRetry={() => void history.reload()} />}
        {history.loading ? <Skeleton h={90} radius="md" /> : <Stack gap="md">{history.data?.comments.map((entry) => <Group key={entry.id} align="start" wrap="nowrap"><Avatar size={30} radius="xl" color="cyan">{entry.author.displayName.slice(0, 1)}</Avatar><div style={{ flex: 1 }}><Group justify="space-between"><Text size="sm" fw={650}>{entry.author.displayName}</Text>{(isAdmin || entry.author.id === currentUserID) && <ActionIcon color="red" variant="subtle" aria-label={`Delete comment by ${entry.author.displayName}`} onClick={() => void removeComment(entry.id)}><IconTrash size={15} /></ActionIcon>}</Group><Text size="sm" style={{ whiteSpace: 'pre-wrap' }}>{entry.body}</Text><Text size="xs" c="dimmed">{formatDateTime(entry.createdAt)}</Text></div></Group>)}{history.data?.comments.length === 0 && <Text size="sm" c="dimmed">No comments yet.</Text>}</Stack>}
        <Group align="end"><Textarea label="Add comment" autosize minRows={2} flex={1} value={comment} onChange={(event) => setComment(event.currentTarget.value)} /><Button leftSection={<IconMessagePlus size={16} />} disabled={!comment.trim()} onClick={() => void addComment()}>Comment</Button></Group>
        <Divider />
        <Title order={3} size="h4">Activity</Title>
        {history.loading ? <Skeleton h={72} radius="md" /> : <Stack gap="md">{history.data?.activity.map((event) => <Group key={event.id} align="start" wrap="nowrap"><Avatar size={30} radius="xl" color="violet">{event.actor.displayName.slice(0, 1)}</Avatar><div><Text size="sm"><Text component="span" fw={650}>{event.actor.displayName}</Text> {event.detail.charAt(0).toLowerCase() + event.detail.slice(1)}</Text><Text size="xs" c="dimmed">{formatDateTime(event.createdAt)}</Text></div></Group>)}</Stack>}
      </>}
      <Group justify={item ? "space-between" : "flex-end"}>{item && <Text size="xs" c="dimmed">Created {formatDate(item.createdAt)}</Text>}{canEdit && <Button disabled={!title.trim()} onClick={() => void save()}>{item ? 'Save issue' : 'Create issue'}</Button>}</Group>
    </Stack>
  </Modal>;
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' }).format(new Date(value));
}

function formatDateTime(value: string) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value));
}
