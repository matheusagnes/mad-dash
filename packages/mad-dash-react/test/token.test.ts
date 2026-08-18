/** Unit tests for the ttl/JWT helpers and the caching token hook. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import {
  DEFAULT_TTL_SECONDS,
  normalizeToken,
  readJwtExp,
  refreshDelayMs,
  resolveTtl,
} from '../src/token';
import { useMadDashToken } from '../src/useMadDashToken';
import { jwtWithExp } from './harness';

describe('readJwtExp', () => {
  it('reads the exp claim from a well-formed JWT', () => {
    expect(readJwtExp(jwtWithExp(1893456000))).toBe(1893456000);
  });

  it('returns null for anything that is not a three-part JWT', () => {
    expect(readJwtExp('opaque-token')).toBeNull();
    expect(readJwtExp('a.b')).toBeNull();
    expect(readJwtExp('a.!!!not-base64!!!.c')).toBeNull();
  });

  it('returns null when the payload has no numeric exp', () => {
    const noExp = Buffer.from(JSON.stringify({ sub: 'embed:x' })).toString('base64url');
    expect(readJwtExp(`aGVhZGVy.${noExp}.sig`)).toBeNull();
  });
});

describe('resolveTtl precedence', () => {
  const future = Math.floor(Date.now() / 1000) + 900;

  it('prefers an explicit expiresIn', () => {
    expect(resolveTtl({ token: jwtWithExp(future), expiresIn: 120 })).toBe(120);
  });

  it('accepts ttl as an alias', () => {
    expect(resolveTtl({ token: 'x', ttl: 45 })).toBe(45);
  });

  it('falls back to expiresAt', () => {
    const at = new Date(Date.now() + 200_000).toISOString();
    expect(resolveTtl({ token: 'x', expiresAt: at })).toBeGreaterThan(190);
  });

  it('falls back to the JWT exp claim for a bare string', () => {
    expect(resolveTtl(jwtWithExp(future))).toBeGreaterThan(890);
  });

  it('falls back to the default for an opaque string', () => {
    expect(resolveTtl('opaque')).toBe(DEFAULT_TTL_SECONDS);
  });

  it('ignores an already-expired exp', () => {
    expect(resolveTtl(jwtWithExp(Math.floor(Date.now() / 1000) - 10))).toBe(DEFAULT_TTL_SECONDS);
  });
});

describe('normalizeToken / refreshDelayMs', () => {
  it('collapses both provider shapes', () => {
    expect(normalizeToken('abc')).toEqual({ token: 'abc', ttl: DEFAULT_TTL_SECONDS });
    expect(normalizeToken({ token: 'abc', expiresIn: 60 })).toEqual({ token: 'abc', ttl: 60 });
  });

  it('schedules at 80% of the lifetime, with a floor', () => {
    expect(refreshDelayMs(600)).toBe(480_000);
    expect(refreshDelayMs(0)).toBe(1000);
  });
});

describe('useMadDashToken', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  const ctx = { dashboard: '01jdash', params: { customer_id: '42' } };

  it('returns a referentially stable provider', () => {
    const { result, rerender } = renderHook(() => useMadDashToken(async () => 'tok'));
    const first = result.current;
    rerender();
    expect(result.current).toBe(first);
  });

  it('caches until 80% of the ttl has elapsed', async () => {
    const fetchToken = vi.fn(async () => ({ token: 'tok-1', expiresIn: 600 }));
    const { result } = renderHook(() => useMadDashToken(fetchToken));

    await act(async () => {
      await result.current(ctx);
      await result.current(ctx);
    });
    expect(fetchToken).toHaveBeenCalledTimes(1);

    // Still fresh at 400s.
    await act(async () => {
      vi.setSystemTime(Date.now() + 400_000);
      await result.current(ctx);
    });
    expect(fetchToken).toHaveBeenCalledTimes(1);

    // Stale past 480s.
    await act(async () => {
      vi.setSystemTime(Date.now() + 100_000);
      await result.current(ctx);
    });
    expect(fetchToken).toHaveBeenCalledTimes(2);
  });

  it('re-mints when the scope (dashboard or params) changes', async () => {
    const fetchToken = vi.fn(async () => ({ token: 'tok', expiresIn: 600 }));
    const { result } = renderHook(() => useMadDashToken(fetchToken));

    await act(async () => {
      await result.current(ctx);
      await result.current({ ...ctx, params: { customer_id: '43' } });
      await result.current({ ...ctx, dashboard: '01jother' });
    });
    expect(fetchToken).toHaveBeenCalledTimes(3);
  });

  it('is insensitive to param key order', async () => {
    const fetchToken = vi.fn(async () => ({ token: 'tok', expiresIn: 600 }));
    const { result } = renderHook(() => useMadDashToken(fetchToken));

    await act(async () => {
      await result.current({ dashboard: 'd', params: { a: '1', b: '2' } });
      await result.current({ dashboard: 'd', params: { b: '2', a: '1' } });
    });
    expect(fetchToken).toHaveBeenCalledTimes(1);
  });

  it('coalesces concurrent calls into one request', async () => {
    let resolve!: (v: { token: string; expiresIn: number }) => void;
    const fetchToken = vi.fn(
      () => new Promise<{ token: string; expiresIn: number }>((r) => (resolve = r)),
    );
    const { result } = renderHook(() => useMadDashToken(fetchToken));

    await act(async () => {
      const a = result.current(ctx);
      const b = result.current(ctx);
      resolve({ token: 'tok-1', expiresIn: 600 });
      const [ra, rb] = await Promise.all([a, b]);
      expect(ra).toEqual(rb);
    });
    expect(fetchToken).toHaveBeenCalledTimes(1);
  });

  it('does not cache a failure', async () => {
    let attempt = 0;
    const fetchToken = vi.fn(async () => {
      if (++attempt === 1) throw new Error('boom');
      return { token: 'tok-2', expiresIn: 600 };
    });
    const { result } = renderHook(() => useMadDashToken(fetchToken));

    await act(async () => {
      await expect(result.current(ctx)).rejects.toThrow('boom');
      await expect(result.current(ctx)).resolves.toMatchObject({ token: 'tok-2' });
    });
    expect(fetchToken).toHaveBeenCalledTimes(2);
  });
});
