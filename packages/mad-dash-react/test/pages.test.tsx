/** The pages of a person: who says who they are, and when it is asked again. */
import { describe, expect, it, vi } from 'vitest';
import { render } from '@testing-library/react';
import { MadDashPages } from '../src/MadDashPages';
import { EMBED_BASE, EMBED_ORIGIN, harness } from './harness';

const READY = { v: 1, type: 'embed:ready', capabilities: ['pages'] };

describe('<MadDashPages>', () => {
  it('has nothing of the person in the address, and sends what was signed only to the server', async () => {
    const signIn = vi.fn().mockResolvedValue({ jwt: 'signed-1' });
    const { container } = render(
      <MadDashPages
        baseUrl={EMBED_BASE}
        signIn={signIn}
        dashboard="D1"
        theme={{ mode: 'dark' }}
        locale="fr"
      />,
    );
    const h = harness(container);
    expect(h.iframe.getAttribute('src')).toBe(
      `${EMBED_BASE}/inside.html?host=${encodeURIComponent(window.location.origin)}`,
    );
    expect(signIn).not.toHaveBeenCalled();

    await h.fromEmbed(READY, { origin: 'https://evil.example' });
    expect(signIn).not.toHaveBeenCalled();
    await h.fromEmbed(READY);
    expect(h.posts).toEqual([
      {
        data: {
          v: 1,
          type: 'host:enter',
          jwt: 'signed-1',
          dashboard: 'D1',
          theme: { mode: 'dark' },
          locale: 'fr',
        },
        targetOrigin: EMBED_ORIGIN,
      },
    ]);
    expect(container.innerHTML).not.toContain('signed-1');
  });

  it('asks for another one before the session ends, and when another dashboard is asked for', async () => {
    let count = 0;
    const signIn = vi.fn(() => `signed-${++count}`);
    const onLoad = vi.fn();
    const pages = (dashboard?: string, mode: 'light' | 'dark' = 'light') => (
      <MadDashPages
        baseUrl={EMBED_BASE}
        signIn={signIn}
        theme={{ mode }}
        onLoad={onLoad}
        {...(dashboard ? { dashboard } : {})}
      />
    );
    const { container, rerender } = render(pages());
    const h = harness(container);
    await h.fromEmbed(READY);
    await h.fromEmbed({ v: 1, type: 'embed:loaded', name: '' });
    expect(onLoad).toHaveBeenCalledTimes(1);
    await h.fromEmbed({ v: 1, type: 'embed:renew' });
    expect(h.ofType('host:enter').map(({ jwt }) => jwt)).toEqual(['signed-1', 'signed-2']);

    rerender(pages(undefined, 'dark')); // no need to sign in again for a color
    expect(h.ofType('host:theme')).toEqual([{ v: 1, type: 'host:theme', theme: { mode: 'dark' } }]);
    expect(signIn).toHaveBeenCalledTimes(2);

    rerender(pages('D2', 'dark'));
    await vi.waitFor(() =>
      expect(h.ofType('host:enter')[2]).toMatchObject({ jwt: 'signed-3', dashboard: 'D2' }),
    );
  });

  it('tells what failed, in the server of the page and in ours', async () => {
    const onError = vi.fn();
    const { container } = render(
      <MadDashPages
        baseUrl={EMBED_BASE}
        signIn={() => Promise.reject(new Error('nobody is signed in'))}
        onError={onError}
      />,
    );
    const h = harness(container);
    await h.fromEmbed(READY);
    await vi.waitFor(() =>
      expect(onError).toHaveBeenCalledWith({
        code: 'sdk.sign_in_failed',
        message: 'nobody is signed in',
      }),
    );
    expect(h.ofType('host:enter')).toEqual([]);
    await h.fromEmbed({ v: 1, type: 'embed:error', code: 'embed.invalid_token', message: 'No.' });
    expect(onError).toHaveBeenLastCalledWith({ code: 'embed.invalid_token', message: 'No.' });
  });
});
