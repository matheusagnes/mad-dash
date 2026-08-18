/**
 * Credential rotation: the proactive 80%-of-ttl timer, the reactive
 * `token.expired` recovery, and the params/dashboard re-init path.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render } from '@testing-library/react';
import { MadDashDashboard } from '../src/MadDashDashboard';
import { EMBED_BASE, EMBED_ORIGIN, READY, harness, jwtWithExp } from './harness';

const DASH = '01j8zzzzzzzzzzzzzzzzzzzzzz';

describe('token refresh scheduling', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('rotates via host:token at 80% of the ttl', async () => {
    let n = 0;
    const provider = vi.fn(async () => ({ token: `tok-${++n}`, expiresIn: 600 }));

    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token={provider} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    expect(provider).toHaveBeenCalledTimes(1);
    expect((h.ofType('host:init')[0]!.session as Record<string, unknown>).token).toBe('tok-1');

    // 80% of 600s = 480s. Nothing before that.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(479_000);
    });
    expect(h.ofType('host:token')).toHaveLength(0);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000);
    });

    const rotations = h.ofType('host:token');
    expect(rotations).toHaveLength(1);
    expect(rotations[0]).toMatchObject({ v: 1, type: 'host:token', token: 'tok-2', ttl: 600 });
    expect(h.posts[h.posts.length - 1]!.targetOrigin).toBe(EMBED_ORIGIN);
  });

  it('keeps rotating on the new ttl after each refresh', async () => {
    let n = 0;
    const provider = vi.fn(async () => ({ token: `tok-${++n}`, expiresIn: 100 }));
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token={provider} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    for (let i = 0; i < 3; i++) {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(80_000);
      });
    }
    expect(h.ofType('host:token')).toHaveLength(3);
    expect(provider).toHaveBeenCalledTimes(4); // 1 init + 3 rotations
  });

  it('derives the ttl from the JWT exp claim when none is supplied', async () => {
    const exp = Math.floor(Date.now() / 1000) + 300;
    const provider = vi.fn(async () => jwtWithExp(exp));

    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token={provider} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    // Floored, so a sub-second sliver may shave 1s off — never rounded up.
    expect((h.ofType('host:init')[0]!.session as Record<string, unknown>).ttl).toBeGreaterThan(295);
    expect(
      (h.ofType('host:init')[0]!.session as Record<string, unknown>).ttl,
    ).toBeLessThanOrEqual(300);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(239_000); // < 80% of 300s
    });
    expect(h.ofType('host:token')).toHaveLength(0);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000);
    });
    expect(h.ofType('host:token')).toHaveLength(1);
  });

  it('never schedules a rotation for a static string token', async () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="static" />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    });
    expect(h.ofType('host:token')).toHaveLength(0);
  });

  it('reports a failing provider through onError instead of throwing', async () => {
    const onError = vi.fn();
    const provider = vi.fn(async () => {
      throw new Error('mint endpoint down');
    });
    const { container } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token={provider}
        onError={onError}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    expect(h.posts).toHaveLength(0);
    expect(onError).toHaveBeenCalledWith({
      code: 'sdk.token_failed',
      message: 'mint endpoint down',
    });
  });
});

describe('reactive recovery', () => {
  it('rotates immediately when the embed reports token.expired', async () => {
    let n = 0;
    const provider = vi.fn(async () => ({ token: `tok-${++n}`, expiresIn: 600 }));
    const onError = vi.fn();

    const { container } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token={provider}
        onError={onError}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    await h.fromEmbed({
      v: 1,
      type: 'embed:error',
      code: 'token.expired',
      message: 'Unauthenticated',
    });

    const rotations = h.ofType('host:token');
    expect(rotations).toHaveLength(1);
    expect(rotations[0]).toMatchObject({ token: 'tok-2' });
    // The error still surfaces — the host may want to log it.
    expect(onError).toHaveBeenCalledWith({ code: 'token.expired', message: 'Unauthenticated' });
  });

  it('does not attempt recovery for a static token', async () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="static" />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    await h.fromEmbed({ v: 1, type: 'embed:error', code: 'token.expired', message: 'gone' });

    expect(h.ofType('host:token')).toHaveLength(0);
  });

  it('sends host:token when a new static token is swapped in', async () => {
    const { container, rerender } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="tok-a" />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    await act(async () => {
      rerender(<MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="tok-b" />);
      await Promise.resolve();
    });

    expect(h.ofType('host:token')).toHaveLength(1);
    expect(h.ofType('host:token')[0]).toMatchObject({ token: 'tok-b' });
  });
});

describe('locked params', () => {
  it('passes dashboard + params to the token provider so it can mint scoped', async () => {
    const provider = vi.fn(async () => ({ token: 'tok', expiresIn: 600 }));
    const { container } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token={provider}
        params={{ customer_id: '42' }}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    expect(provider).toHaveBeenCalledWith({
      dashboard: DASH,
      params: { customer_id: '42' },
    });
  });

  it('re-mints and replays host:init when params change', async () => {
    let n = 0;
    const provider = vi.fn(async () => ({ token: `tok-${++n}`, expiresIn: 600 }));
    const { container, rerender } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token={provider}
        params={{ customer_id: '42' }}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    expect(h.ofType('host:init')).toHaveLength(1);

    await act(async () => {
      rerender(
        <MadDashDashboard
          baseUrl={EMBED_BASE}
          dashboard={DASH}
          token={provider}
          params={{ customer_id: '77' }}
        />,
      );
      await Promise.resolve();
      await Promise.resolve();
    });

    const inits = h.ofType('host:init');
    expect(inits).toHaveLength(2);
    expect((inits[1]!.session as Record<string, unknown>).token).toBe('tok-2');
    expect(provider).toHaveBeenLastCalledWith({
      dashboard: DASH,
      params: { customer_id: '77' },
    });
  });

  it('does not re-init when params are merely reordered', async () => {
    const provider = vi.fn(async () => ({ token: 'tok', expiresIn: 600 }));
    const { container, rerender } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token={provider}
        params={{ a: '1', b: '2' }}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    await act(async () => {
      rerender(
        <MadDashDashboard
          baseUrl={EMBED_BASE}
          dashboard={DASH}
          token={provider}
          params={{ b: '2', a: '1' }}
        />,
      );
      await Promise.resolve();
    });

    expect(h.ofType('host:init')).toHaveLength(1);
  });

  it('re-inits when the dashboard prop changes', async () => {
    let n = 0;
    const provider = vi.fn(async () => ({ token: `tok-${++n}`, expiresIn: 600 }));
    const { container, rerender } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token={provider} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    await act(async () => {
      rerender(
        <MadDashDashboard baseUrl={EMBED_BASE} dashboard="01jotherotherother" token={provider} />,
      );
      await Promise.resolve();
      await Promise.resolve();
    });

    const inits = h.ofType('host:init');
    expect(inits).toHaveLength(2);
    expect((inits[1]!.session as Record<string, unknown>).dashboardUlid).toBe(
      '01jotherotherother',
    );
  });
});
