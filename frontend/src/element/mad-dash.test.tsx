import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import './mad-dash';
import type { MadDashElement } from './mad-dash';

const BASE = 'https://dash.example';
const fetched = vi.fn();

beforeEach(() => {
  fetched.mockResolvedValue(Response.json({ data: { token: 'tok-1', expiresIn: 600 } }));
  vi.stubGlobal('fetch', fetched);
});
afterEach(() => {
  document.head.innerHTML = '';
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
  fetched.mockReset();
});

const settled = () => new Promise((resolve) => setTimeout(resolve, 0));

async function placed(html: string) {
  document.body.innerHTML = html;
  const element = document.querySelector('mad-dash, mad-dash-pages') as MadDashElement;
  const iframe = element.shadowRoot!.querySelector('iframe')!;
  const sent: Array<Record<string, unknown>> = [];
  // jsdom opens no iframe inside a shadow root.
  const own = {
    postMessage: (message: Record<string, unknown>) => void sent.push(message),
  } as unknown as Window;
  Object.defineProperty(iframe, 'contentWindow', { value: own });
  const answer = async (message: object, origin = BASE) => {
    window.dispatchEvent(
      new MessageEvent('message', { data: { v: 1, ...message }, origin, source: own }),
    );
    await settled();
  };
  return { element, iframe, sent, answer };
}

describe('<mad-dash>', () => {
  it('asks for a timeline by its own name', async () => {
    const { sent, answer } = await placed(
      `<mad-dash base-url="${BASE}" timeline="T1" token-url="/analytics/token"></mad-dash>`,
    );
    await answer({ type: 'embed:ready', capabilities: [] });
    const [, request] = fetched.mock.calls[0] as [URL, RequestInit];
    expect(JSON.parse(request.body as string)).toEqual({ timeline: 'T1' });
    expect(sent[0]).toMatchObject({ type: 'host:init', session: { timelineUlid: 'T1' } });
    expect(sent[0]?.session).not.toHaveProperty('dashboardUlid');
  });

  it('asks the server of the page for a token, and never writes it anywhere', async () => {
    document.head.innerHTML = '<meta name="csrf-token" content="csrf-1">';
    const { element, iframe, sent, answer } = await placed(
      `<mad-dash base-url="${BASE}" dashboard="D1" widget="W1" token-url="/analytics/token" mode="dark" filters='{"region":"sul"}'></mad-dash>`,
    );
    expect(iframe.src).toBe(
      `${BASE}/embed.html?host=${encodeURIComponent(window.location.origin)}`,
    );
    const heard: string[] = [];
    for (const name of ['ready', 'load', 'error']) {
      element.addEventListener(name, () => heard.push(name));
    }
    await answer({ type: 'embed:ready', capabilities: [] }, 'https://evil.example');
    expect(fetched).not.toHaveBeenCalled();
    await answer({ type: 'embed:ready', capabilities: [] });

    const [address, request] = fetched.mock.calls[0] as [URL, RequestInit];
    expect(address.pathname).toBe('/analytics/token');
    expect(request.headers).toMatchObject({ 'X-CSRF-TOKEN': 'csrf-1' });
    expect(JSON.parse(request.body as string)).toEqual({ dashboard: 'D1', widget: 'W1' });
    expect(sent).toEqual([
      expect.objectContaining({
        type: 'host:init',
        session: expect.objectContaining({ dashboardUlid: 'D1', token: 'tok-1' }),
        theme: { mode: 'dark' },
        filters: { region: 'sul' },
      }),
    ]);
    await answer({ type: 'embed:loaded', name: 'Vendas' });
    expect(heard).toEqual(['ready', 'load']);
    expect(document.documentElement.outerHTML).not.toContain('tok-1');
  });

  it('does not send the CSRF token to another site', async () => {
    document.head.innerHTML = '<meta name="csrf-token" content="csrf-1">';
    const { answer } = await placed(
      `<mad-dash base-url="${BASE}" dashboard="D1" token-url="https://other.example/token"></mad-dash>`,
    );
    await answer({ type: 'embed:ready', capabilities: [] });
    const [, request] = fetched.mock.calls[0] as [URL, RequestInit];
    expect(request.headers).not.toHaveProperty('X-CSRF-TOKEN');
  });

  it('changes filters by attribute and by property in the same iframe, and tells what fails', async () => {
    fetched.mockResolvedValueOnce(new Response(null, { status: 403 }));
    const { element, iframe, sent, answer } = await placed(
      `<mad-dash base-url="${BASE}" dashboard="D1" token-url="/token"></mad-dash>`,
    );
    const errors: unknown[] = [];
    element.addEventListener('error', (event) =>
      errors.push((event as unknown as CustomEvent).detail),
    );
    const { src } = iframe;
    await answer({ type: 'embed:ready', capabilities: [] });
    expect(errors).toEqual([{ code: 'sdk.token_failed', message: '/token answered 403' }]);

    await answer({ type: 'embed:ready', capabilities: [] });
    element.setAttribute('filters', '{"region":"sul"}');
    await settled();
    element.filters = { year: 2026 };
    await settled();
    expect(sent.filter((message) => message.type === 'host:filters')).toEqual([
      expect.objectContaining({ filters: { region: 'sul' } }),
      expect.objectContaining({ filters: { region: null, year: 2026 } }),
    ]);
    expect(iframe.src).toBe(src);
  });

  it('stops hearing when it leaves the page', async () => {
    const { element, sent, answer } = await placed(
      `<mad-dash base-url="${BASE}" dashboard="D1" token="t"></mad-dash>`,
    );
    element.remove();
    await answer({ type: 'embed:ready', capabilities: [] });
    expect(sent).toEqual([]);
  });
});

describe('<mad-dash-pages>', () => {
  it('asks the server of the page who the person is, each time that it is needed', async () => {
    document.head.innerHTML = '<meta name="csrf-token" content="csrf-1">';
    fetched
      .mockResolvedValueOnce(Response.json({ jwt: 'signed-1' }))
      .mockResolvedValueOnce(Response.json({ jwt: 'signed-2' }));
    const { iframe, sent, answer } = await placed(
      `<mad-dash-pages base-url="${BASE}" sign-in-url="/analytics/sign-in" dashboard="D1" mode="dark" height="600"></mad-dash-pages>`,
    );
    expect(iframe.src).toBe(
      `${BASE}/inside.html?host=${encodeURIComponent(window.location.origin)}`,
    );
    expect(iframe.style.height).toBe('600px');
    await answer({ type: 'embed:ready', capabilities: ['pages'] }, 'https://evil.example');
    expect(fetched).not.toHaveBeenCalled();
    await answer({ type: 'embed:ready', capabilities: ['pages'] });
    const [address, request] = fetched.mock.calls[0] as [URL, RequestInit];
    expect(address.pathname).toBe('/analytics/sign-in');
    expect(request.headers).toMatchObject({ 'X-CSRF-TOKEN': 'csrf-1' });
    await answer({ type: 'embed:renew' });
    expect(sent).toEqual([
      expect.objectContaining({
        type: 'host:enter',
        jwt: 'signed-1',
        dashboard: 'D1',
        theme: { mode: 'dark' },
      }),
      expect.objectContaining({ type: 'host:enter', jwt: 'signed-2' }),
    ]);
    expect(document.documentElement.outerHTML).not.toContain('signed-');
  });
});
