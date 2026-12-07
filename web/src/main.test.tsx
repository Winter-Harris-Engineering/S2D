import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { RootOptions } from 'react-dom/client';

const render = vi.fn();
const createRoot = vi.fn((_root: Element, _options: RootOptions) => ({ render }));
vi.mock('react-dom/client', () => ({ createRoot }));
vi.mock('./App', () => ({ default: () => null }));
vi.mock('./auth', () => ({ AuthProvider: ({ children }: { children: React.ReactNode }) => children }));

beforeEach(() => {
  document.body.innerHTML = '<div id="root"></div>';
  createRoot.mockClear();
  render.mockClear();
  vi.resetModules();
});

afterEach(() => vi.restoreAllMocks());

it('mounts the complete application provider tree', async () => {
  await import('./main');
  expect(createRoot).toHaveBeenCalledWith(document.getElementById('root'), expect.any(Object));
  expect(render).toHaveBeenCalledOnce();
  const error = vi.spyOn(console, 'error').mockImplementation(() => {});
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
  const options = createRoot.mock.calls[0][1];
  options.onUncaughtError?.(new Error('private render detail'), {});
  options.onRecoverableError?.(new Error('private render detail'), {});
  expect(error).toHaveBeenCalledExactlyOnceWith('[S2D web] Uncaught render error');
  expect(warn).toHaveBeenCalledExactlyOnceWith('[S2D web] Recoverable render error');
});
