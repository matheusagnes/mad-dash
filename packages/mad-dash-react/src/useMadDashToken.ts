/**
 * useMadDashToken — a stable token provider that caches a minted token until
 * it is close to expiring.
 *
 * The component already refreshes on a timer and on `token.expired`, so this
 * hook exists for the other half of the problem: making sure a *re-render*,
 * a params change, or a recovery attempt does not hit your minting endpoint
 * more often than necessary, and that concurrent callers share one in-flight
 * request instead of racing.
 *
 * Your `fetchToken` must call YOUR backend, which holds the mad-dash API key and
 * calls `POST /api/v1/dashboards/{ulid}/embed-token`. The key must never
 * reach the browser.
 */
import { useMemo, useRef } from 'react';
import {
  normalizeToken,
  REFRESH_AT_FRACTION,
  type MadDashTimelineTokenContext,
  type MadDashTokenContext,
  type MadDashTokenProvider,
  type MadDashTokenResult,
} from './token';

type Context = MadDashTokenContext | MadDashTimelineTokenContext;

export interface UseMadDashTokenOptions {
  /**
   * Treat a cached token as stale once this fraction of its lifetime has been
   * spent. Defaults to `0.8`, matching the component's refresh schedule.
   */
  refreshAtFraction?: number;
}

interface CacheEntry {
  token: string;
  /** Epoch ms after which the cached token is considered stale. */
  staleAt: number;
  /** Identity of the context this token was minted for. */
  scope: string;
}

function scopeOf(context: Context): string {
  if ('timeline' in context) return JSON.stringify(['timeline', context.timeline]);
  const params = context.params ?? {};
  return JSON.stringify([
    context.dashboard,
    Object.keys(params)
      .sort()
      .map((k) => [k, params[k]]),
  ]);
}

/**
 * Wrap an async minting function into a cached provider suitable for the
 * `token` prop of `<MadDashDashboard />`.
 *
 * ```tsx
 * const token = useMadDashToken(async ({ dashboard, params }) => {
 *   const res = await fetch('/api/embed-token', {
 *     method: 'POST',
 *     headers: { 'Content-Type': 'application/json' },
 *     body: JSON.stringify({ dashboard, params }),
 *   });
 *   if (!res.ok) throw new Error('Could not mint an embed token');
 *   return res.json(); // { token, expiresIn }
 * });
 *
 * <MadDashDashboard baseUrl="https://dash.example.com" dashboard={id} token={token} />
 * ```
 *
 * For a timeline: `useMadDashToken<MadDashTimelineTokenContext>(async ({ timeline }) => …)`.
 */
export function useMadDashToken<C extends Context = MadDashTokenContext>(
  fetchToken: (context: C) => Promise<string | MadDashTokenResult> | string | MadDashTokenResult,
  options: UseMadDashTokenOptions = {},
): (context: C) => Promise<string | MadDashTokenResult> {
  const { refreshAtFraction = REFRESH_AT_FRACTION } = options;

  // Refs keep the returned provider referentially stable, so passing it
  // straight into the component never re-triggers its effects.
  const fetchRef = useRef(fetchToken);
  fetchRef.current = fetchToken;
  const fractionRef = useRef(refreshAtFraction);
  fractionRef.current = refreshAtFraction;

  const cache = useRef<CacheEntry | null>(null);
  const inflight = useRef<{ scope: string; promise: Promise<MadDashTokenResult> } | null>(null);

  return useMemo(
    () =>
      async function provide(context: C) {
        const scope = scopeOf(context);
        const now = Date.now();

        const hit = cache.current;
        if (hit && hit.scope === scope && hit.staleAt > now) {
          return hit.token;
        }

        // Coalesce concurrent requests for the same scope.
        const pending = inflight.current;
        if (pending && pending.scope === scope) return pending.promise;

        const promise = (async () => {
          const raw = await fetchRef.current(context);
          const { token, ttl } = normalizeToken(raw);
          cache.current = {
            token,
            staleAt: Date.now() + ttl * fractionRef.current * 1000,
            scope,
          };
          return { token, expiresIn: ttl } satisfies MadDashTokenResult;
        })();

        inflight.current = { scope, promise };
        try {
          return await promise;
        } finally {
          if (inflight.current?.promise === promise) inflight.current = null;
        }
      },
    [],
  );
}

/** Re-exported for convenience when typing your own minting function. */
export type { MadDashTokenContext, MadDashTokenProvider, MadDashTokenResult };
