import { ActionIcon, Alert, Avatar, Badge, Button, Divider, Group, Modal, MultiSelect, Select, Skeleton, Stack, Text, Textarea, TextInput, Title } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconLink, IconMessagePlus, IconTrash } from '@tabler/icons-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, jsonBody } from '../../api';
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

// The editable fields of an issue, as the dialog holds them. dueAt is a date.
interface IssueDraft {
  title: string;
  description: string;
  acceptanceNotes: string;
  status: WorkItemStatus;
  priority: WorkItemPriority;
  assigneeId: string;
  milestoneId: string;
  labelIds: string[];
  dueAt: string;
}
type DraftField = keyof IssueDraft;

const fieldLabels: Record<DraftField, string> = {
  title: 'Title', description: 'Description', acceptanceNotes: 'Acceptance notes', status: 'Status', priority: 'Priority',
  assigneeId: 'Assignee', milestoneId: 'Milestone', labelIds: 'Labels', dueAt: 'Due date',
};
const draftFields = Object.keys(fieldLabels) as DraftField[];

function draftOf(item?: WorkItem): IssueDraft {
  return {
    title: item?.title ?? '', description: item?.description ?? '', acceptanceNotes: item?.acceptanceNotes ?? '',
    status: item?.status ?? 'backlog', priority: item?.priority ?? 'medium', assigneeId: item?.assigneeId ?? '',
    milestoneId: item?.milestoneId ?? '', labelIds: item?.labels?.map((label) => label.id) ?? [], dueAt: item?.dueAt?.slice(0, 10) ?? '',
  };
}

function sameValue(field: DraftField, left: IssueDraft, right: IssueDraft) {
  return field === 'labelIds' ? [...left.labelIds].sort().join() === [...right.labelIds].sort().join() : left[field] === right[field];
}

function changedFields(from: IssueDraft, to: IssueDraft) {
  return draftFields.filter((field) => !sameValue(field, from, to));
}

function requestBody(draft: IssueDraft, fields: DraftField[]) {
  const body: Record<string, unknown> = {};
  for (const field of fields) body[field] = draft[field];
  if (fields.includes('dueAt')) body.dueAt = draft.dueAt ? new Date(`${draft.dueAt}T12:00:00Z`).toISOString() : '';
  return body;
}

function fieldList(fields: DraftField[]) {
  const names = fields.map((field) => fieldLabels[field]);
  return names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
}

export function WorkItemDialog({ opened, projectID, members, labels, milestones, currentUserID, isAdmin, item, canEdit, focusCommentID, onClose, onSaved }: {
  opened: boolean;
  projectID: string;
  members: ProjectMember[];
  labels: ProjectLabel[];
  milestones: ProjectMilestone[];
  currentUserID: string;
  isAdmin: boolean;
  item?: WorkItem;
  canEdit: boolean;
  // The comment a link opened the issue at, from #comment-<ID>.
  focusCommentID?: string;
  onClose(): void;
  onSaved(): Promise<void>;
}) {
  const [draft, setDraft] = useState<IssueDraft>(draftOf());
  // The issue as the dialog opened it, and the newest version the dialog has seen.
  const [original, setOriginal] = useState<WorkItem>();
  const [latest, setLatest] = useState<WorkItem>();
  const [conflict, setConflict] = useState<{ fields: DraftField[]; current: WorkItem } | null>(null);
  const setField = <K extends DraftField>(field: K, value: IssueDraft[K]) => setDraft((current) => ({ ...current, [field]: value }));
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

  // A comment's link opens the issue at that comment: once the discussion has
  // loaded, scroll to the comment and focus it, once per opening. The timer
  // runs after the dialog's focus trap, which focuses the first field from a
  // timer set when the dialog opened.
  const focusedComment = useRef('');
  useEffect(() => {
    if (!opened) focusedComment.current = '';
    if (!opened || !focusCommentID || focusedComment.current === focusCommentID || !history.data) return;
    const timer = window.setTimeout(() => {
      const target = document.getElementById(`comment-${focusCommentID}`);
      if (!target) return;
      focusedComment.current = focusCommentID;
      target.scrollIntoView({ block: 'center' });
      target.focus({ preventScroll: true });
    });
    return () => window.clearTimeout(timer);
  }, [opened, focusCommentID, history.data]);

  // Start a draft when the dialog opens, shows another issue, or receives a newer
  // version; a fresh copy of the same version keeps what the person typed.
  useEffect(() => {
    if (!opened) return;
    setDraft(draftOf(item));
    setOriginal(item);
    setLatest(item);
    setConflict(null);
    setComment('');
    setError('');
  }, [opened, item?.id, item?.version]); // eslint-disable-line react-hooks/exhaustive-deps

  // Send only the fields this person changed, and only if the issue is still at
  // the version the dialog last saw. If someone else changed other fields, save
  // again on top of their changes; if they changed the same fields, ask.
  const saveChanges = async (base: WorkItem): Promise<void> => {
    const mine = changedFields(draftOf(original), draft);
    if (mine.length === 0) return onSaved();
    try {
      await api(`/projects/${projectID}/work-items/${base.id}`, { method: 'PATCH', ...jsonBody({ ...requestBody(draft, mine), ifVersion: base.version }) });
    } catch (cause) {
      if (!(cause instanceof ApiError) || cause.status !== 409) throw cause;
      const current = cause.problem.item as WorkItem;
      setLatest(current);
      const theirs = draftOf(current);
      const overlap = mine.filter((field) => !sameValue(field, draftOf(original), theirs) && !sameValue(field, draft, theirs));
      if (overlap.length === 0) return saveChanges(current);
      setConflict({ fields: overlap, current });
      return;
    }
    notifications.show({ color: 'teal', message: `Issue #${base.number} updated` });
    await onSaved();
  };

  const save = async () => {
    setError('');
    setConflict(null);
    try {
      if (item) {
        await saveChanges(latest ?? item);
        return;
      }
      await api(`/projects/${projectID}/work-items`, { method: 'POST', ...jsonBody(requestBody(draft, draftFields)) });
      notifications.show({ color: 'teal', message: 'Issue created' });
      await onSaved();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Unable to save issue');
    }
  };

  // Keep the other person's changes and drop this draft.
  const discard = () => {
    const current = conflict!.current;
    setDraft(draftOf(current));
    setOriginal(current);
    setConflict(null);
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

  // Copy the issue's web link; servers before 0.3.0 send no url, so build it.
  const copyLink = async () => {
    const link = item!.url ?? `${window.location.origin}/projects/${projectID}/issues/${item!.number}`;
    try {
      await navigator.clipboard.writeText(link);
      notifications.show({ color: 'teal', message: `Copied the link to issue #${item!.number}` });
    } catch {
      notifications.show({ color: 'red', message: `Unable to copy the link. Copy it from the address bar: ${link}` });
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
      {conflict && <Alert color="yellow" title="This issue changed while you were editing">
        <Text size="sm">{fieldList(conflict.fields)} changed since you opened it. Your draft is kept.</Text>
        <Group gap="xs" mt="sm">
          <Button size="xs" onClick={() => void save()}>Overwrite with my changes</Button>
          <Button size="xs" variant="default" onClick={discard}>Discard my changes</Button>
        </Group>
      </Alert>}
      <TextInput label="Title" required readOnly={!canEdit} data-autofocus value={draft.title} onChange={(event) => setField('title', event.currentTarget.value)} />
      <Textarea label="Description" minRows={4} autosize maxRows={12} readOnly={!canEdit} placeholder="Describe the context and intended outcome." value={draft.description} onChange={(event) => setField('description', event.currentTarget.value)} />
      <Textarea label="Acceptance notes" minRows={3} autosize maxRows={10} readOnly={!canEdit} placeholder="State how the team will know this work is complete." value={draft.acceptanceNotes} onChange={(event) => setField('acceptanceNotes', event.currentTarget.value)} />
      <Group grow align="start">
        <Select label="Status" readOnly={!canEdit} data={statuses} value={draft.status} onChange={(value) => setField('status', value as WorkItemStatus)} />
        <Select label="Priority" readOnly={!canEdit} data={priorities} value={draft.priority} onChange={(value) => setField('priority', value as WorkItemPriority)} />
        <TextInput label="Due date" type="date" readOnly={!canEdit} value={draft.dueAt} onChange={(event) => setField('dueAt', event.currentTarget.value)} />
      </Group>
      <Group grow align="start">
        <Select label="Assignee" readOnly={!canEdit} clearable searchable placeholder="Unassigned" data={members.map((member) => ({ value: member.user.id, label: `${member.user.displayName} · ${member.role}` }))} value={draft.assigneeId || null} onChange={(value) => setField('assigneeId', value ?? '')} />
        <Select label="Milestone" readOnly={!canEdit} clearable searchable placeholder="No milestone" data={milestones.map((milestone) => ({ value: milestone.id, label: `${milestone.title}${milestone.closed ? ' · closed' : ''}` }))} value={draft.milestoneId || null} onChange={(value) => setField('milestoneId', value ?? '')} />
      </Group>
      <MultiSelect label="Labels" readOnly={!canEdit} searchable data={labels.map((label) => ({ value: label.id, label: label.name }))} value={draft.labelIds} onChange={(value) => setField('labelIds', value)} />
      {item?.labels?.length ? <Group gap="xs">{item.labels.map((label) => <Badge key={label.id} color={label.color} variant="filled">{label.name}</Badge>)}</Group> : null}
      {item && <>
        <Divider />
        <Title order={3} size="h4">Discussion</Title>
        {history.error && <AsyncError title="Discussion unavailable" detail={history.error} onRetry={() => void history.reload()} />}
        {history.loading ? <Skeleton h={90} radius="md" /> : <Stack gap="md">{history.data?.comments.map((entry) => <Group key={entry.id} id={`comment-${entry.id}`} tabIndex={-1} role="article" aria-label={`Comment by ${entry.author.displayName}`} data-linked={entry.id === focusCommentID || undefined} className="issue-comment" align="start" wrap="nowrap"><Avatar size={30} radius="xl" color="cyan">{entry.author.displayName.slice(0, 1)}</Avatar><div style={{ flex: 1 }}><Group justify="space-between"><Text size="sm" fw={650}>{entry.author.displayName}</Text>{(isAdmin || entry.author.id === currentUserID) && <ActionIcon color="red" variant="subtle" aria-label={`Delete comment by ${entry.author.displayName}`} onClick={() => void removeComment(entry.id)}><IconTrash size={15} /></ActionIcon>}</Group><Text size="sm" style={{ whiteSpace: 'pre-wrap' }}>{entry.body}</Text><Text size="xs" c="dimmed">{formatDateTime(entry.createdAt)}</Text></div></Group>)}{history.data?.comments.length === 0 && <Text size="sm" c="dimmed">No comments yet.</Text>}</Stack>}
        <Group align="end"><Textarea label="Add comment" autosize minRows={2} flex={1} value={comment} onChange={(event) => setComment(event.currentTarget.value)} /><Button leftSection={<IconMessagePlus size={16} />} disabled={!comment.trim()} onClick={() => void addComment()}>Comment</Button></Group>
        <Divider />
        <Title order={3} size="h4">Activity</Title>
        {history.loading ? <Skeleton h={72} radius="md" /> : <Stack gap="md">{history.data?.activity.map((event) => <Group key={event.id} align="start" wrap="nowrap"><Avatar size={30} radius="xl" color="violet">{event.actor.displayName.slice(0, 1)}</Avatar><div><Text size="sm"><Text component="span" fw={650}>{event.actor.displayName}</Text> {event.detail.charAt(0).toLowerCase() + event.detail.slice(1)}</Text><Text size="xs" c="dimmed">{formatDateTime(event.createdAt)}</Text></div></Group>)}</Stack>}
      </>}
      <Group justify={item ? "space-between" : "flex-end"}>{item && <Text size="xs" c="dimmed">Created {formatDate(item.createdAt)}</Text>}<Group gap="sm">{item && <Button variant="default" leftSection={<IconLink size={16} />} onClick={() => void copyLink()}>Copy link</Button>}{canEdit && <Button disabled={!draft.title.trim() || Boolean(conflict)} onClick={() => void save()}>{item ? 'Save issue' : 'Create issue'}</Button>}</Group></Group>
    </Stack>
  </Modal>;
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' }).format(new Date(value));
}

function formatDateTime(value: string) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value));
}
