import { act, renderHook, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useAsyncResource } from './useAsyncResource';

describe('useAsyncResource', () => {
  it('loads data and exposes a stable completion state', async () => {
    const loader = vi.fn().mockResolvedValue({ value: 42 });
    const { result } = renderHook(() => useAsyncResource(loader, 'Load failed'));
    await waitFor(() => expect(result.current.data).toEqual({ value: 42 }));
    expect(result.current.loading).toBe(false);
    expect(result.current.error).toBe('');
    expect(loader).toHaveBeenCalledOnce();
  });

  it('surfaces failures and retries successfully', async () => {
    const loader = vi.fn().mockRejectedValueOnce(new Error('Service unavailable')).mockResolvedValue('ready');
    const { result } = renderHook(() => useAsyncResource(loader, 'Load failed'));
    await waitFor(() => expect(result.current.error).toBe('Service unavailable'));
    await act(async () => { await result.current.reload(); });
    expect(result.current.data).toBe('ready');
    expect(result.current.error).toBe('');
  });

  it('does not call a disabled resource', async () => {
    const loader = vi.fn().mockResolvedValue('unused');
    const { result } = renderHook(() => useAsyncResource(loader, 'Load failed', false));
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(loader).not.toHaveBeenCalled();
    expect(result.current.data).toBeNull();
  });
});
