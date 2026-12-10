import type { ProjectLabel } from './extendedTypes';

export type Role = 'admin' | 'user';
export type ProjectRole = 'owner' | 'editor' | 'viewer';
export type WorkItemStatus = 'backlog' | 'ready' | 'in_progress' | 'done';
export type WorkItemPriority = 'low' | 'medium' | 'high' | 'urgent';

export interface User {
  id: string;
  email: string;
  displayName: string;
  role: Role;
  disabled: boolean;
  createdAt: string;
}

export interface AccountSession {
  id: string;
  kind: 'browser' | 'cli';
  current: boolean;
  expiresAt: string;
  createdAt: string;
}

export interface Organization {
  id: string;
  name: string;
  slug: string;
  createdAt: string;
}

export interface Team {
  id: string;
  organizationId: string;
  name: string;
  slug: string;
  createdAt: string;
}

export interface OrganizationMembership {
  user: User;
  direct: boolean;
  teams: Team[];
}

export interface Project {
  id: string;
  organizationId: string;
  name: string;
  slug: string;
  description: string;
  ownerId: string;
  currentRole: ProjectRole;
  createdAt: string;
}

export interface ProjectMember {
  user: User;
  role: ProjectRole;
  createdAt: string;
}

export interface ProjectTeamAccess {
  team: Team;
  role: ProjectRole;
  createdAt: string;
}

export interface WorkItem {
  id: string;
  projectId: string;
  number: number;
  title: string;
  description: string;
  acceptanceNotes: string;
  status: WorkItemStatus;
  priority: WorkItemPriority;
  assigneeId?: string;
  assignee?: { id: string; displayName: string; email: string };
  milestoneId?: string;
  milestone?: { id: string; title: string; closed: boolean };
  dueAt?: string;
  labels: ProjectLabel[];
  creatorId: string;
  createdAt: string;
  updatedAt: string;
  // Rises by one with every change; updates name the version they started from.
  version: number;
  // The issue's web link, from server 0.3.0.
  url?: string;
}

export interface WorkItemActivity {
  id: string;
  workItemId: string;
  actor: User;
  action: 'created' | 'updated';
  detail: string;
  createdAt: string;
}
