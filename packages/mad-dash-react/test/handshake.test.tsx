/**
 * Handshake, origin locking and the three outbound message types.
 * Mirrors frontend/public/embed-demo.html, the product's host fixture.
 */
import { describe, expect, it, vi } from 'vitest';
import { render } from '@testing-library/react';
import { MadDashDashboard } from '../src/MadDashDashboard';
import type { MadDashFilters, MadDashHooks } from '../src/protocol';
import { EMBED_BASE, EMBED_ORIGIN, READY, harness } from './harness';

const SRC = `https://dash.example.com/embed.html?host=${encodeURIComponent(window.location.origin)}`;
const DASH = '01j8zzzzzzzzzzzzzzzzzzzzzz';

describe('handshake', () => {
  it('renders the iframe at {baseUrl}/embed.html with no credentials in the URL', () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="tok-1" />,
    );
    const iframe = container.querySelector('iframe')!;
    expect(iframe.getAttribute('src')).toBe(SRC);
    // The invariant the whole design rests on.
    expect(iframe.getAttribute('src')).not.toContain('tok-1');
    expect(iframe.getAttribute('src')).not.toContain(DASH);
    expect(iframe.getAttribute('title')).toBe('mad-dash dashboard');
  });

  it('tolerates a trailing slash on baseUrl', () => {
    const { container } = render(
      <MadDashDashboard baseUrl="https://dash.example.com/" dashboard={DASH} token="t" />,
    );
    expect(container.querySelector('iframe')!.getAttribute('src')).toBe(SRC);
  });

  it('answers embed:ready with host:init, origin-pinned, and fires onReady', async () => {
    const onReady = vi.fn();
    const { container } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token="tok-1"
        theme={{ mode: 'dark', accent: '#1e55e8' }}
        locale="pt-BR"
        onReady={onReady}
      />,
    );
    const h = harness(container);

    expect(h.posts).toHaveLength(0); // nothing before the embed asks
    await h.fromEmbed(READY);

    expect(h.posts).toHaveLength(1);
    const [post] = h.posts;
    expect(post!.targetOrigin).toBe(EMBED_ORIGIN); // never '*'
    expect(post!.data).toMatchObject({
      v: 1,
      type: 'host:init',
      session: {
        apiBase: 'https://dash.example.com/api/embed/v1',
        dashboardUlid: DASH,
        token: 'tok-1',
      },
      theme: { mode: 'dark', accent: '#1e55e8' },
      locale: 'pt-BR',
    });
    expect(onReady).toHaveBeenCalledTimes(1);
  });

  it('ignores messages from a wrong origin', async () => {
    const onReady = vi.fn();
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" onReady={onReady} />,
    );
    const h = harness(container);

    await h.fromEmbed(READY, { origin: 'https://evil.example.com' });

    expect(h.posts).toHaveLength(0);
    expect(onReady).not.toHaveBeenCalled();
  });

  it('ignores messages from the right origin but the wrong source window', async () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" />,
    );
    const h = harness(container);

    // Same origin, but not our iframe's contentWindow.
    await h.fromEmbed(READY, { source: window });
    expect(h.posts).toHaveLength(0);

    await h.fromEmbed(READY, { source: null });
    expect(h.posts).toHaveLength(0);
  });

  it('ignores foreign protocol versions and non-embed message types', async () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" />,
    );
    const h = harness(container);

    await h.fromEmbed({ v: 2, type: 'embed:ready', capabilities: [] });
    await h.fromEmbed({ v: 1, type: 'host:init' }); // wrong direction
    await h.fromEmbed('not-an-object');
    await h.fromEmbed(null);

    expect(h.posts).toHaveLength(0);
  });

  it('reports an invalid baseUrl through onError', () => {
    const onError = vi.fn();
    render(<MadDashDashboard baseUrl="not-a-url" dashboard={DASH} token="t" onError={onError} />);
    expect(onError).toHaveBeenCalledWith(expect.objectContaining({ code: 'sdk.invalid_base_url' }));
  });
});

describe('filters', () => {
  const page = (filters?: MadDashFilters) => (
    <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" filters={filters} />
  );

  it('go with the handshake and then change alone, without another iframe', async () => {
    const { container, rerender } = render(page({ region: 'north' }));
    const h = harness(container);
    await h.fromEmbed(READY);
    expect(h.ofType('host:init')[0]!.filters).toEqual({ region: 'north' });

    rerender(page({ region: 'north' }));
    expect(h.ofType('host:filters')).toHaveLength(0);

    rerender(page({ region: ['north', 'south'], year: 2026 }));
    rerender(page({ year: 2026 }));
    expect(h.ofType('host:filters').map((m) => m.filters)).toEqual([
      { region: ['north', 'south'], year: 2026 },
      { region: null, year: 2026 },
    ]);
    expect(h.ofType('host:init')).toHaveLength(1);
    expect(container.querySelector('iframe')).toBe(h.iframe);
  });
});

describe('what the page is told', () => {
  it('knows when the dashboard is on the screen', async () => {
    const onLoad = vi.fn();
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" onLoad={onLoad} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    expect(onLoad).not.toHaveBeenCalled();
    await h.fromEmbed({ v: 1, type: 'embed:loaded', name: 'Sales' });
    expect(onLoad).toHaveBeenCalledWith({ name: 'Sales' });
  });

  it('knows when the iframe never answers', async () => {
    vi.useFakeTimers();
    const onError = vi.fn();
    render(<MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" onError={onError} />);
    await vi.advanceTimersByTimeAsync(21_000);
    expect(onError).toHaveBeenCalledWith(expect.objectContaining({ code: 'sdk.no_answer' }));
    vi.useRealTimers();
  });
});

describe('theme', () => {
  it('re-sends host:theme when the theme prop changes', async () => {
    const { container, rerender } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token="t"
        theme={{ mode: 'light' }}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    expect(h.ofType('host:theme')).toHaveLength(0); // init already carried it

    rerender(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token="t"
        theme={{ mode: 'dark', accent: '#ff0000' }}
      />,
    );

    const themes = h.ofType('host:theme');
    expect(themes).toHaveLength(1);
    expect(themes[0]).toMatchObject({
      v: 1,
      type: 'host:theme',
      theme: { mode: 'dark', accent: '#ff0000' },
    });
    expect(h.posts[h.posts.length - 1]!.targetOrigin).toBe(EMBED_ORIGIN);
  });

  it('does not re-send an identical theme', async () => {
    const { container, rerender } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" theme={{ mode: 'dark' }} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    rerender(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" theme={{ mode: 'dark' }} />,
    );
    expect(h.ofType('host:theme')).toHaveLength(0);
  });
});

describe('inbound embed messages', () => {
  it('applies embed:resize to the iframe height', async () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" minHeight={200} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    await h.fromEmbed({ v: 1, type: 'embed:resize', height: 940 });

    expect(h.iframe.style.height).toBe('940px');
  });

  it('never shrinks below minHeight and can be disabled', async () => {
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" minHeight={480} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    await h.fromEmbed({ v: 1, type: 'embed:resize', height: 120 });
    expect(h.iframe.style.height).toBe('480px');

    const second = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token="t"
        minHeight={300}
        autoResize={false}
      />,
    );
    const h2 = harness(second.container);
    await h2.fromEmbed(READY);
    await h2.fromEmbed({ v: 1, type: 'embed:resize', height: 900 });
    expect(h2.iframe.style.height).toBe('300px');
  });

  it('propagates embed:error to onError', async () => {
    const onError = vi.fn();
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" onError={onError} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    await h.fromEmbed({
      v: 1,
      type: 'embed:error',
      code: 'embed.invalid_token',
      message: 'Invalid token',
    });

    expect(onError).toHaveBeenCalledWith({
      code: 'embed.invalid_token',
      message: 'Invalid token',
    });
  });

  it('propagates embed:filter and embed:navigate', async () => {
    const onFilterChange = vi.fn();
    const onNavigate = vi.fn();
    const { container } = render(
      <MadDashDashboard
        baseUrl={EMBED_BASE}
        dashboard={DASH}
        token="t"
        onFilterChange={onFilterChange}
        onNavigate={onNavigate}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);

    await h.fromEmbed({
      v: 1,
      type: 'embed:filter',
      filters: { region: 'south' },
    });
    expect(onFilterChange).toHaveBeenCalledWith({ region: 'south' });

    await h.fromEmbed({
      v: 1,
      type: 'embed:navigate',
      target: { dashboard: '01jaaa', params: { x: 1 } },
    });
    expect(onNavigate).toHaveBeenCalledWith({
      dashboard: '01jaaa',
      params: { x: 1 },
    });
  });
});

describe('what the page does in place of the iframe', () => {
  it('sends the hooks with the first message and again when they change', async () => {
    const page = (hooks?: MadDashHooks) => (
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="tok-1" hooks={hooks} />
    );
    const { container, rerender } = render(page({ clicks: 'only', links: true }));
    const h = harness(container);
    await h.fromEmbed(READY);
    expect(h.ofType('host:init')[0]).toMatchObject({
      hooks: { clicks: 'only', links: true },
    });

    rerender(page({ links: true, clicks: 'only' }));
    expect(h.ofType('host:hooks')).toHaveLength(0);
    rerender(page({ noData: { text: 'Nothing yet' } }));
    rerender(page());
    expect(h.ofType('host:hooks').map((message) => message.hooks)).toEqual([
      { noData: { text: 'Nothing yet' } },
      {},
    ]);
  });

  it('tells of a click only what a click is', async () => {
    const onClick = vi.fn();
    const { container } = render(
      <MadDashDashboard baseUrl={EMBED_BASE} dashboard={DASH} token="t" onClick={onClick} />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    const point = {
      card: { ulid: 'c', name: 'Sales' },
      label: 'SP',
      values: ['SP'],
    };
    await h.fromEmbed({
      v: 1,
      type: 'embed:click',
      ...point,
      metric: 'revenue',
      more: 1,
    });
    expect(onClick).toHaveBeenCalledWith({ ...point, metric: 'revenue' });
    await h.fromEmbed({ v: 1, type: 'embed:click', ...point }, { origin: 'https://evil.example' });
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
