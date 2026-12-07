import { describe, expect, it } from 'vitest';
import { dueLabel, localDateKey } from './dueDates';

describe('calendar due dates', () => {
  it('uses the browser calendar day with zero-padded boundaries', () => {
    expect(localDateKey(new Date(2026, 0, 1, 0, 0))).toBe('2026-01-01');
    expect(localDateKey(new Date(2026, 9, 8, 23, 59))).toBe('2026-10-08');
  });

  it('labels overdue, today, and future work without marking completed work overdue', () => {
    const item = { dueAt: '2026-10-08T12:00:00Z', status: 'ready' as const };
    expect(dueLabel(item, '2026-10-09')).toMatchObject({ color: 'red', text: expect.stringContaining('Overdue') });
    expect(dueLabel(item, '2026-10-08')).toEqual({ color: 'orange', text: 'Due today' });
    expect(dueLabel(item, '2026-10-07')).toMatchObject({ color: 'gray', text: expect.stringContaining('Due') });
    expect(dueLabel({ ...item, status: 'done' }, '2026-10-09')).toBeNull();
    expect(dueLabel({ status: 'ready' }, '2026-10-09')).toBeNull();
  });
});
