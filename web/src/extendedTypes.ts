import type { User } from './types';

export interface ProjectLabel {
  id: string;
  projectId: string;
  name: string;
  color: string;
  createdAt: string;
}

export interface ProjectMilestone {
  id: string;
  projectId: string;
  title: string;
  description: string;
  dueAt?: string;
  closed: boolean;
  openCount: number;
  doneCount: number;
  createdAt: string;
}

export interface WorkItemComment {
  id: string;
  workItemId: string;
  author: User;
  body: string;
  createdAt: string;
  // Opens the issue at this comment.
  url?: string;
}

export interface AuditEvent {
  id: string;
  actor?: User;
  action: string;
  targetType: string;
  targetId: string;
  targetName: string;
  detail: string;
  createdAt: string;
}

export interface PageMetadata {
  limit: number;
  total: number;
  nextCursor?: string;
}
