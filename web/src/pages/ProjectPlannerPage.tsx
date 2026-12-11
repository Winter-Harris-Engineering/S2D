import {
  Alert,
  Avatar,
  Badge,
  Breadcrumbs,
  Button,
  Card,
  Divider,
  Group,
  SegmentedControl,
  Select,
  Skeleton,
  Stack,
  Table,
  Text,
  TextInput,
  ThemeIcon,
  Title,
  VisuallyHidden,
} from '@mantine/core';
import {
  IconArrowLeft,
  IconChevronRight,
  IconLayoutKanban,
  IconList,
  IconPlus,
  IconSearch,
  IconSettings,
  IconUsers,
} from '@tabler/icons-react';
import { useCallback, useState } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { api } from '../api';
import { useAuth } from '../auth';
import { AsyncError } from '../components/AsyncState';
import { useAsyncResource } from '../hooks/useAsyncResource';
import type { Project, ProjectMember, WorkItem, WorkItemPriority, WorkItemStatus } from '../types';
import { ProjectMembersDialog } from '../components/management/ProjectMembersDialog';
import { ProjectSettingsDialog } from '../components/management/ProjectSettingsDialog';
import { PlanningFieldsDialog } from '../components/planning/PlanningFieldsDialog';
import { WorkItemDialog } from '../components/planning/WorkItemDialog';
import type { ProjectLabel, ProjectMilestone } from '../extendedTypes';

import { dueLabel, localDateKey } from '../dueDates';
const statuses: Array<{ value: WorkItemStatus; label: string; color: string }> = [
  { value: 'backlog', label: 'Backlog', color: 'gray' },
  { value: 'ready', label: 'Ready', color: 'blue' },
  { value: 'in_progress', label: 'In progress', color: 'violet' },
  { value: 'done', label: 'Done', color: 'teal' },
];

const priorities: Array<{ value: WorkItemPriority; label: string; color: string }> = [
  { value: 'low', label: 'Low', color: 'gray' },
  { value: 'medium', label: 'Medium', color: 'blue' },
  { value: 'high', label: 'High', color: 'orange' },
  { value: 'urgent', label: 'Urgent', color: 'red' },
];

export function ProjectPlannerPage() {
  const { projectID = '', issueNumber } = useParams();
  const navigate = useNavigate();
  const { hash } = useLocation();
  // A comment's link ends in #comment-<comment ID>.
  const focusCommentID = hash.startsWith('#comment-') ? hash.slice('#comment-'.length) : undefined;
  const { user } = useAuth();
  const [view, setView] = useState<'board' | 'list'>('board');
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState<string | null>(null);
  const [priority, setPriority] = useState<string | null>(null);
  const [assignee, setAssignee] = useState<string | null>(null);
  const [cursor, setCursor] = useState('');
  const [milestone, setMilestone] = useState<string | null>(null);
  const [label, setLabel] = useState<string | null>(null);
  const [due, setDue] = useState<string | null>(null);
  const today = localDateKey(new Date());
  const [previousCursors, setPreviousCursors] = useState<string[]>([]);
  const [creating, setCreating] = useState(false);
  const [editingSettings, setEditingSettings] = useState(false);
  const [managingAccess, setManagingAccess] = useState(false);
  const [managingFields, setManagingFields] = useState(false);

  const load = useCallback(async () => {
    const parameters = new URLSearchParams({ limit: '50' });
    if (cursor) parameters.set('cursor', cursor);
    if (query.trim()) parameters.set('q', query.trim());
    if (statusFilter) parameters.set('status', statusFilter);
    if (priority) parameters.set('priority', priority);
    if (assignee) parameters.set('assignee', assignee);
    if (milestone) parameters.set('milestone', milestone);
    if (label) parameters.set('label', label);
    if (due) { parameters.set('due', due); parameters.set('today', today); }
    const [projectResult, memberResult, itemResult, labelResult, milestoneResult] = await Promise.all([
      api<{ project: Project }>('/projects/' + projectID),
      api<{ members: ProjectMember[] }>('/projects/' + projectID + '/members'),
      api<{ items: WorkItem[]; page: { total: number; nextCursor?: string } }>('/projects/' + projectID + '/work-items?' + parameters),
      api<{ labels: ProjectLabel[] }>('/projects/' + projectID + '/labels'),
      api<{ milestones: ProjectMilestone[] }>('/projects/' + projectID + '/milestones'),
    ]);
    return { project: projectResult.project, members: memberResult.members, items: itemResult.items, page: itemResult.page, labels: labelResult.labels, milestones: milestoneResult.milestones };
  }, [projectID, cursor, query, statusFilter, priority, assignee, milestone, label, due, today]);
  const { data, error, reload, loading } = useAsyncResource(load, 'Unable to load project planner', Boolean(projectID));
  const project = data?.project ?? null;
  const members = data?.members ?? [];
  const items = data?.items ?? [];
  const labels = data?.labels ?? [];
  const milestones = data?.milestones ?? [];
  const loadIssue = useCallback(() => api<{ item: WorkItem }>('/projects/' + projectID + '/work-items/by-number/' + issueNumber), [projectID, issueNumber]);
  const { data: issueData, loading: issueLoading, error: issueError } = useAsyncResource(loadIssue, 'Unable to load issue', Boolean(issueNumber));
  const selected = issueNumber ? (issueData?.item?.number === Number(issueNumber) ? issueData.item : items.find((item) => item.number === Number(issueNumber)) ?? null) : null;
  const resetPage = () => { setCursor(''); setPreviousCursors([]); };
  const closeIssue = () => navigate(`/projects/${projectID}`);
  const openIssue = (item: WorkItem) => navigate(`/projects/${projectID}/issues/${item.number}`);

  const filtered = items;
  const page = data?.page ?? { total: items.length, nextCursor: '' };

  if (error) return <Stack maw={850} mx="auto"><AsyncError title="Project unavailable" detail={error} onRetry={() => void reload()} /><Button component={Link} to="/projects" variant="light">Back to projects</Button></Stack>;
  if (!project) return <Stack maw={1300} mx="auto"><Skeleton h={42} w="38%" /><Skeleton h={86} /><Skeleton h={420} /></Stack>;

  const canEdit = user?.role === 'admin' || project.currentRole === 'owner' || project.currentRole === 'editor';
  const canManageAccess = user?.role === 'admin' || project.currentRole === 'owner';
  const memberByID = new Map(members.map((member) => [member.user.id, member]));

  return (
    <Stack gap="lg" maw={1400} mx="auto">
      <Breadcrumbs separator={<IconChevronRight size={14} />}>
        <Button component={Link} to="/projects" variant="subtle" size="compact-sm" leftSection={<IconArrowLeft size={14} />}>Projects</Button>
        <Text size="sm">{project.name}</Text>
      </Breadcrumbs>

      <Group justify="space-between" align="start">
        <div>
          <Group gap="sm"><Title order={1}>{project.name}</Title><Badge variant="light">{project.currentRole}</Badge></Group>
          {project.description && <Text c="dimmed" mt="sm" maw={760}>{project.description}</Text>}
        </div>
        <Group>
          {canEdit && <Button variant="default" onClick={() => setManagingFields(true)}>Planning fields</Button>}
          {canManageAccess && <Button variant="default" leftSection={<IconSettings size={16} />} onClick={() => setEditingSettings(true)}>Settings</Button>}
          {canManageAccess && <Button variant="default" leftSection={<IconUsers size={16} />} onClick={() => setManagingAccess(true)}>Access</Button>}
          {canEdit && <Button leftSection={<IconPlus size={17} />} onClick={() => setCreating(true)}>New issue</Button>}
        </Group>
      </Group>

      {!canEdit && <Alert color="blue" variant="light">You have viewer access. You can inspect and filter project work, while editors and owners manage it.</Alert>}
      {issueNumber && !selected && !issueLoading && <Alert color="red" title="Issue not found">{issueError || 'Issue #' + issueNumber + ' does not exist in this project.'}<Button variant="subtle" color="red" ml="sm" onClick={closeIssue}>Back to board</Button></Alert>}

      {milestones.length > 0 && <Card withBorder radius="lg" p="md">
        <Stack gap="xs">
          <Title order={2} size="h4">Milestones</Title>
          <Group gap="xs">{milestones.map((entry) => <Button key={entry.id} size="compact-sm" variant={milestone === entry.id ? 'filled' : 'light'} color={entry.closed ? 'gray' : 'violet'} aria-pressed={milestone === entry.id} onClick={() => { resetPage(); setMilestone(milestone === entry.id ? null : entry.id); }}>{entry.title} · {entry.openCount} open · {entry.doneCount} done</Button>)}</Group>
        </Stack>
      </Card>}
      <Card withBorder radius="lg" p="md">
        <Group justify="space-between" align="end">
          <Group align="end" gap="sm" className="planner-filters">
            <TextInput aria-label="Search issues" placeholder="Search issues" leftSection={<IconSearch size={16} />} value={query} onChange={(event) => { resetPage(); setQuery(event.currentTarget.value); }} />
            <Select aria-label="Filter by status" placeholder="Status" clearable w={160} data={statuses.map(({ value, label }) => ({ value, label }))} value={statusFilter} onChange={(value) => { resetPage(); setStatusFilter(value); }} />
            <Select aria-label="Filter by priority" placeholder="Priority" clearable w={150} data={priorities.map(({ value, label }) => ({ value, label }))} value={priority} onChange={(value) => { resetPage(); setPriority(value); }} />
            <Select aria-label="Filter by assignee" placeholder="Assignee" clearable searchable w={210} data={[{ value: 'unassigned', label: 'Unassigned' }, ...members.map((member) => ({ value: member.user.id, label: member.user.displayName }))]} value={assignee} onChange={(value) => { resetPage(); setAssignee(value); }} />
            <Select aria-label="Filter by milestone" placeholder="Milestone" clearable searchable w={210} data={[{ value: 'none', label: 'No milestone' }, ...milestones.map((entry) => ({ value: entry.id, label: entry.title }))]} value={milestone} onChange={(value) => { resetPage(); setMilestone(value); }} />
            <Select aria-label="Filter by label" placeholder="Label" clearable searchable w={180} data={[{ value: 'none', label: 'No labels' }, ...labels.map((entry) => ({ value: entry.id, label: entry.name }))]} value={label} onChange={(value) => { resetPage(); setLabel(value); }} />
            <Select aria-label="Filter by due date" placeholder="Due date" clearable w={165} data={[{ value: 'overdue', label: 'Overdue' }, { value: 'upcoming', label: 'Today and later' }]} value={due} onChange={(value) => { resetPage(); setDue(value); }} />
            {(query || statusFilter || priority || assignee || milestone || label || due) && <Button variant="subtle" color="gray" onClick={() => { resetPage(); setQuery(''); setStatusFilter(null); setPriority(null); setAssignee(null); setMilestone(null); setLabel(null); setDue(null); }}>Clear</Button>}
          </Group>
          <SegmentedControl aria-label="Planner view" value={view} onChange={(value) => setView(value as 'board' | 'list')} data={[{ value: 'board', label: <Group gap={6}><IconLayoutKanban size={15} /><span>Board</span></Group> }, { value: 'list', label: <Group gap={6}><IconList size={15} /><span>List</span></Group> }]} />
        </Group>
      </Card>

      {page.total === 0 && !query && !statusFilter && !priority && !assignee && !milestone && !label && !due ? (
        <Card withBorder radius="lg" p={55} ta="center">
          <ThemeIcon mx="auto" size={56} radius="xl" variant="light"><IconLayoutKanban size={27} /></ThemeIcon>
          <Title order={3} mt="md">Plan the first piece of work</Title>
          <Text c="dimmed" mt="xs">Create an issue to start shaping the backlog for {project.name}.</Text>
          {canEdit && <Button mt="lg" leftSection={<IconPlus size={16} />} onClick={() => setCreating(true)}>New issue</Button>}
        </Card>
      ) : filtered.length === 0 ? (
        <Card withBorder radius="lg" p={45} ta="center"><Title order={3}>No issues match these filters</Title><Text c="dimmed" mt="xs">Clear or adjust the filters to see more project work.</Text></Card>
      ) : view === 'board' ? (
        <div className="planner-board">
          {statuses.map((status) => {
            const columnItems = filtered.filter((item) => item.status === status.value);
            return <section key={status.value} className="planner-column" aria-labelledby={`planner-status-${status.value}`}>
              <Group justify="space-between" mb="sm"><Group gap="xs"><span className={`status-dot status-${status.value}`} aria-hidden="true" /><Title id={`planner-status-${status.value}`} order={2} size="h4">{status.label}<VisuallyHidden>, {columnItems.length} {columnItems.length === 1 ? 'issue' : 'issues'}</VisuallyHidden></Title></Group><Badge color={status.color} variant="light" aria-hidden="true">{columnItems.length}</Badge></Group>
              <Stack gap="sm">
                {columnItems.map((item) => <WorkItemCard key={item.id} item={item} today={today} assigneeName={item.assigneeId ? memberByID.get(item.assigneeId)?.user.displayName : undefined} onOpen={() => openIssue(item)} />)}
                {columnItems.length === 0 && <Text size="sm" c="dimmed" ta="center" py="xl">No issues</Text>}
              </Stack>
            </section>;
          })}
        </div>
      ) : (
        <Card withBorder radius="lg" p={0}>
          <Table.ScrollContainer minWidth={800}>
            <Table highlightOnHover verticalSpacing="md">
              <Table.Thead><Table.Tr><Table.Th>Issue</Table.Th><Table.Th>Status</Table.Th><Table.Th>Priority</Table.Th><Table.Th>Assignee</Table.Th><Table.Th>Due</Table.Th><Table.Th>Updated</Table.Th></Table.Tr></Table.Thead>
              <Table.Tbody>{filtered.map((item) => <Table.Tr key={item.id}><Table.Td><Button variant="subtle" color="dark" px={0} onClick={() => openIssue(item)}>#{item.number} · {item.title}</Button></Table.Td><Table.Td><StatusBadge status={item.status} /></Table.Td><Table.Td><PriorityBadge priority={item.priority} /></Table.Td><Table.Td><Assignee name={item.assigneeId ? memberByID.get(item.assigneeId)?.user.displayName : undefined} /></Table.Td><Table.Td><DueBadge item={item} today={today} /></Table.Td><Table.Td><Text size="sm" c="dimmed">{formatDate(item.updatedAt)}</Text></Table.Td></Table.Tr>)}</Table.Tbody>
            </Table>
          </Table.ScrollContainer>
        </Card>
      )}

      {loading && <Text size="sm" c="dimmed">Loading issues…</Text>}
      <Group justify="space-between">
        <Text size="sm" c="dimmed" role="status" aria-live="polite" aria-atomic="true">{page.total > 0 ? `Showing ${previousCursors.length * 50 + 1}–${previousCursors.length * 50 + items.length} of ${page.total} issues` : 'Showing 0 issues'}</Text>
        {page.total > 0 && <Group gap="xs">
          <Button variant="default" disabled={previousCursors.length === 0 || loading} onClick={() => { setCursor(previousCursors.at(-1) ?? ''); setPreviousCursors((values) => values.slice(0, -1)); }}>Previous</Button>
          <Button variant="default" disabled={!page.nextCursor || loading} onClick={() => { setPreviousCursors((values) => [...values, cursor]); setCursor(page.nextCursor ?? ''); }}>Next</Button>
        </Group>}
      </Group>

      <WorkItemDialog opened={creating} projectID={project.id} members={members} labels={labels} milestones={milestones} currentUserID={user?.id ?? ''} isAdmin={user?.role === 'admin'} canEdit={canEdit} onClose={() => setCreating(false)} onSaved={async () => { setCreating(false); await reload(); }} />
      <WorkItemDialog opened={Boolean(selected)} projectID={project.id} members={members} labels={labels} milestones={milestones} currentUserID={user?.id ?? ''} isAdmin={user?.role === 'admin'} item={selected ?? undefined} canEdit={canEdit} focusCommentID={focusCommentID} onClose={closeIssue} onSaved={async () => { closeIssue(); await reload(); }} />
      <ProjectSettingsDialog opened={editingSettings} project={project} members={members} onClose={() => setEditingSettings(false)} onSaved={async () => { setEditingSettings(false); await reload(); }} onDeleted={() => navigate('/projects')} />
      <PlanningFieldsDialog opened={managingFields} projectID={project.id} labels={labels} milestones={milestones} onClose={() => setManagingFields(false)} onChanged={reload} />
      <ProjectMembersDialog project={managingAccess ? project : null} onClose={() => { setManagingAccess(false); void reload(); }} />
    </Stack>
  );
}


function WorkItemCard({ item, today, assigneeName, onOpen }: { item: WorkItem; today: string; assigneeName?: string; onOpen(): void }) {
  return <Card component="button" type="button" withBorder radius="md" p="md" className="work-item-card" onClick={onOpen}>
    <Group justify="space-between" align="start"><Text size="xs" c="dimmed" ff="monospace">#{item.number}</Text><PriorityBadge priority={item.priority} /></Group>
    <Text fw={650} mt="sm" ta="left">{item.title}</Text>
    {item.description && <Text size="sm" c="dimmed" mt="xs" lineClamp={2} ta="left">{item.description}</Text>}
    <Group justify="space-between" mt="md"><Assignee name={assigneeName} /><DueBadge item={item} today={today} /></Group>
  </Card>;
}

function DueBadge({ item, today }: { item: WorkItem; today: string }) {
  const value = dueLabel(item, today);
  return value ? <Badge color={value.color} variant="light" size="sm">{value.text}</Badge> : null;
}

function StatusBadge({ status }: { status: WorkItemStatus }) {
  const value = statuses.find((candidate) => candidate.value === status)!;
  return <Badge color={value.color} variant="light">{value.label}</Badge>;
}

function PriorityBadge({ priority }: { priority: WorkItemPriority }) {
  const value = priorities.find((candidate) => candidate.value === priority)!;
  return <Badge color={value.color} variant="dot" size="sm">{value.label}</Badge>;
}

function Assignee({ name }: { name?: string }) {
  return <Group gap={6} wrap="nowrap"><Avatar size={24} radius="xl" color={name ? 'violet' : 'gray'}>{name?.slice(0, 1) ?? '–'}</Avatar><Text size="xs" c="dimmed" lineClamp={1}>{name ?? 'Unassigned'}</Text></Group>;
}


function formatDate(value: string) {
  return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' }).format(new Date(value));
}

