import type { WorkItem } from './types';

export function localDateKey(value: Date): string {
  const year = value.getFullYear();
  const month = String(value.getMonth() + 1).padStart(2, '0');
  const day = String(value.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

export function dueLabel(item: Pick<WorkItem, 'dueAt' | 'status'>, today: string) {
  if (!item.dueAt || item.status === 'done') return null;
  const date = item.dueAt.slice(0, 10);
  const readable = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' }).format(new Date(`${date}T12:00:00Z`));
  if (date < today) return { text: `Overdue ${readable}`, color: 'red' };
  if (date === today) return { text: 'Due today', color: 'orange' };
  return { text: `Due ${readable}`, color: 'gray' };
}
