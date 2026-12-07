import { api } from './api';

// Management collections are loaded completely so selectors and summary counts
// never silently stop at the API's first cursor page.
export async function apiCollection<T>(path: string, key: string): Promise<T[]> {
  const items: T[] = [];
  const seen = new Set<string>();
  let nextPath = path;
  for (;;) {
    const response = await api<Record<string, unknown>>(nextPath);
    const pageItems = response[key];
    if (!Array.isArray(pageItems)) throw new Error(`Invalid collection response: ${key}`);
    items.push(...pageItems as T[]);
    const cursor = (response.page as { nextCursor?: string } | undefined)?.nextCursor;
    if (!cursor) return items;
    if (seen.has(cursor)) throw new Error('Collection pagination repeated a cursor');
    seen.add(cursor);
    nextPath = `${path}${path.includes('?') ? '&' : '?'}cursor=${encodeURIComponent(cursor)}`;
  }
}
