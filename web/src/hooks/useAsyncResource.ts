import { useCallback, useEffect, useRef, useState } from 'react';

export function useAsyncResource<T>(loader: () => Promise<T>, fallbackMessage: string, enabled = true) {
  const [data, setData] = useState<T | null>(null);
  const [loading, setLoading] = useState(enabled);
  const [error, setError] = useState('');
  const request = useRef(0);

  const reload = useCallback(async () => {
    if (!enabled) {
      setLoading(false);
      return;
    }
    const current = ++request.current;
    setLoading(true);
    setError('');
    try {
      const result = await loader();
      if (request.current === current) setData(result);
    } catch (cause) {
      if (request.current === current) setError(cause instanceof Error ? cause.message : fallbackMessage);
    } finally {
      if (request.current === current) setLoading(false);
    }
  }, [enabled, fallbackMessage, loader]);

  useEffect(() => {
    void reload();
    return () => { request.current += 1; };
  }, [reload]);

  return { data, loading, error, reload };
}
