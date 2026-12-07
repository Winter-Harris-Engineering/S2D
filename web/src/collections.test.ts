import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from './api';
import { apiCollection } from './collections';

vi.mock('./api', () => ({ api: vi.fn() }));
const apiMock = vi.mocked(api);

describe('apiCollection', () => {
  beforeEach(() => apiMock.mockReset());

  it('returns a one-page collection unchanged', async () => {
    apiMock.mockResolvedValue({ teams: [{ id: 'one' }], page: { total: 1 } } as never);
    await expect(apiCollection<{ id: string }>('/teams', 'teams')).resolves.toEqual([{ id: 'one' }]);
    expect(apiMock).toHaveBeenCalledWith('/teams');
  });

  it('follows every cursor and preserves an existing search query', async () => {
    apiMock
      .mockResolvedValueOnce({ users: [{ id: 'first' }], page: { nextCursor: 'next/one' } } as never)
      .mockResolvedValueOnce({ users: [{ id: 'later' }], page: { total: 2 } } as never);
    await expect(apiCollection<{ id: string }>('/admin/users?q=alex', 'users')).resolves.toEqual([{ id: 'first' }, { id: 'later' }]);
    expect(apiMock.mock.calls.map(([path]) => path)).toEqual(['/admin/users?q=alex', '/admin/users?q=alex&cursor=next%2Fone']);
  });

  it('rejects malformed data and a repeating cursor', async () => {
    apiMock.mockResolvedValue({ page: {} } as never);
    await expect(apiCollection('/projects', 'projects')).rejects.toThrow('Invalid collection response: projects');
    apiMock.mockResolvedValue({ projects: [], page: { nextCursor: 'repeat' } } as never);
    await expect(apiCollection('/projects', 'projects')).rejects.toThrow('Collection pagination repeated a cursor');
  });
});
