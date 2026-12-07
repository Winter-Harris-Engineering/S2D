import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, jsonBody } from './api';

describe('api', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('uses the versioned same-origin API and decodes JSON', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ value: 42 }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchMock);
    await expect(api<{ value: number }>('/example')).resolves.toEqual({ value: 42 });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/example', expect.objectContaining({ credentials: 'same-origin' }));
  });

  it('surfaces problem details and supports empty responses', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(new Response(JSON.stringify({ detail: 'No access' }), { status: 403 })).mockResolvedValueOnce(new Response(null, { status: 204 })));
    await expect(api('/protected')).rejects.toEqual(expect.objectContaining({ message: 'No access', status: 403 }));
    await expect(api('/logout', { method: 'POST' })).resolves.toBeUndefined();
    expect(jsonBody({ name: 'Project' })).toEqual({ body: '{"name":"Project"}' });
  });

  it('sets JSON content headers and falls back when an error body is not JSON', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const fetchMock = vi.fn().mockResolvedValue(new Response('not json', { status: 500 }));
    vi.stubGlobal('fetch', fetchMock);
    await expect(api('/projects', { method: 'POST', ...jsonBody({ name: 'Test' }) })).rejects.toMatchObject({ message: 'Request failed (500)', status: 500 });
    const options = fetchMock.mock.calls[0][1] as RequestInit;
    expect(new Headers(options.headers).get('Content-Type')).toBe('application/json');
    expect(warn).toHaveBeenCalledWith('[S2D web] API unavailable', expect.objectContaining({ method: 'POST', status: 500 }));
  });

  it('correlates API diagnostics using the request ID and omits the URL and payload', async () => {
    const debug = vi.spyOn(console, 'debug').mockImplementation(() => {});
    const id = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { headers: { 'X-Request-ID': id } })));
    await api('/items?value=private-query', { method: 'POST', ...jsonBody({ password: 'private-payload' }) });
    expect(debug).toHaveBeenCalledWith('[S2D web] API response', {
      method: 'POST', status: 200, request_id: id, duration_ms: expect.any(Number),
    });
  });

  it('logs network and decode failures while leaving canceled requests quiet', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    const networkError = new Error('private transport detail');
    const signal = AbortSignal.abort();
    vi.stubGlobal('fetch', vi.fn().mockRejectedValueOnce(networkError).mockRejectedValueOnce(networkError)
      .mockResolvedValueOnce(new Response('private response', { headers: { 'X-Request-ID': 'private header' } })));
    await expect(api('/items')).rejects.toBe(networkError);
    await expect(api('/items', { signal })).rejects.toBe(networkError);
    expect(warn).toHaveBeenCalledExactlyOnceWith('[S2D web] API connection failed', { method: 'GET', duration_ms: expect.any(Number) });
    await expect(api('/items')).rejects.toBeInstanceOf(SyntaxError);
    expect(errorLog).toHaveBeenCalledExactlyOnceWith('[S2D web] Invalid API response', {
      method: 'GET', status: 200, request_id: undefined, duration_ms: expect.any(Number),
    });
  });
});
