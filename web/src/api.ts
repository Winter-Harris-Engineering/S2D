export class ApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    // The problem response, including extension members such as a conflict's current item.
    public readonly problem: Record<string, unknown> = {},
  ) {
    super(message);
  }
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers);
  headers.set('Accept', 'application/json');
  if (options.body) headers.set('Content-Type', 'application/json');
  const started = performance.now();
  const method = options.method ?? 'GET';
  const response = await fetch(`/api/v1${path}`, {
    ...options,
    headers,
    credentials: 'same-origin',
  }).catch((error: unknown) => {
    if (!options.signal?.aborted) {
      console.warn('[S2D web] API connection failed', { method, duration_ms: Math.round(performance.now() - started) });
    }
    throw error;
  });
  const id = response.headers.get('X-Request-ID') ?? '';
  const details = {
    method, status: response.status, duration_ms: Math.round(performance.now() - started),
    request_id: /^[A-Z2-7]{26,64}$/.test(id) ? id : undefined,
  };
  if (response.status >= 500) {
    console.warn('[S2D web] API unavailable', details);
  } else {
    console.debug('[S2D web] API response', details);
  }
  if (!response.ok) {
    const problem = (await response.json().catch(() => ({}))) as Record<string, unknown> & { detail?: string };
    throw new ApiError(problem.detail ?? `Request failed (${response.status})`, response.status, problem);
  }
  if (response.status === 204) return undefined as T;
  return (response.json() as Promise<T>).catch((error: unknown) => {
    console.error('[S2D web] Invalid API response', details);
    throw error;
  });
}

export function jsonBody(value: unknown): Pick<RequestInit, 'body'> {
  return { body: JSON.stringify(value) };
}
