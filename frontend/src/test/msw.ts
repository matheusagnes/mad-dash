/**
 * Minimal MSW server helper for jsdom component tests.
 *
 * Wires listen/reset/close into the vitest lifecycle. One jsdom-specific
 * wrinkle: Node's fetch (undici) rejects relative URLs, and lib/http builds
 * relative paths when VITE_API_URL is unset (dev/test). While the server is
 * active we wrap the (already intercepted) fetch to absolutize "/..." paths
 * against the jsdom origin, so requests reach the interceptor. Write handlers
 * with wildcard paths (an asterisk before the /api/... path).
 */
import type { RequestHandler } from 'msw';
import { setupServer } from 'msw/node';
import { afterAll, afterEach, beforeAll } from 'vitest';

export function setupTestServer(...handlers: RequestHandler[]) {
  const server = setupServer(...handlers);
  let restoreFetch: (() => void) | null = null;

  beforeAll(() => {
    server.listen({ onUnhandledRequest: 'error' });

    const interceptedFetch = globalThis.fetch;
    restoreFetch = () => {
      globalThis.fetch = interceptedFetch;
    };
    globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) =>
      typeof input === 'string' && input.startsWith('/')
        ? interceptedFetch(new URL(input, window.location.origin).toString(), init)
        : interceptedFetch(input, init)) as typeof fetch;
  });

  afterEach(() => {
    server.resetHandlers();
  });

  afterAll(() => {
    restoreFetch?.();
    server.close();
  });

  return server;
}
