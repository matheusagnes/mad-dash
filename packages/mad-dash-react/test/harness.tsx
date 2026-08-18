/**
 * Test harness: a fake embed iframe.
 *
 * jsdom never loads the iframe's cross-origin document, but it does give us a
 * real `contentWindow`. That is all the SDK needs, so we stub its
 * `postMessage` to capture outbound traffic and dispatch synthetic
 * MessageEvents (origin + source set) to simulate the embed talking back.
 */
import { act } from '@testing-library/react';
import { vi } from 'vitest';

export const EMBED_BASE = 'https://dash.example.com';
export const EMBED_ORIGIN = 'https://dash.example.com';

export interface PostedMessage {
  data: Record<string, unknown>;
  targetOrigin: string;
}

export interface EmbedHarness {
  iframe: HTMLIFrameElement;
  posts: PostedMessage[];
  /** Outbound messages of a given type, newest last. */
  ofType: (type: string) => Record<string, unknown>[];
  /** Simulate a message FROM the embed (defaults: right origin, right source). */
  fromEmbed: (
    data: unknown,
    opts?: { origin?: string; source?: MessageEventSource | null },
  ) => Promise<void>;
}

/** Attach the capture stub to the iframe rendered by the component. */
export function harness(container: HTMLElement): EmbedHarness {
  const iframe = container.querySelector('iframe');
  if (!iframe) throw new Error('no iframe rendered');
  const win = iframe.contentWindow;
  if (!win) throw new Error('iframe has no contentWindow');

  const posts: PostedMessage[] = [];
  Object.defineProperty(win, 'postMessage', {
    configurable: true,
    writable: true,
    value: vi.fn((data: Record<string, unknown>, targetOrigin: string) => {
      posts.push({ data, targetOrigin });
    }),
  });

  return {
    iframe,
    posts,
    ofType: (type) => posts.filter((p) => p.data.type === type).map((p) => p.data),
    fromEmbed: async (data, opts = {}) => {
      const event = new MessageEvent('message', {
        data,
        origin: opts.origin ?? EMBED_ORIGIN,
        source: (opts.source === undefined ? win : opts.source) as MessageEventSource | null,
      });
      await act(async () => {
        window.dispatchEvent(event);
        // Let the SDK's async token resolution settle.
        await Promise.resolve();
        await Promise.resolve();
      });
    },
  };
}

/** A syntactically valid, unsigned JWT carrying an `exp` claim. */
export function jwtWithExp(expEpochSeconds: number, extra: Record<string, unknown> = {}): string {
  const b64 = (o: unknown) =>
    Buffer.from(JSON.stringify(o))
      .toString('base64')
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');
  return `${b64({ alg: 'HS256', typ: 'JWT', kid: 'k1' })}.${b64({ exp: expEpochSeconds, ...extra })}.sig`;
}

/** The embed's boot broadcast. */
export const READY = { v: 1, type: 'embed:ready', capabilities: ['dashboard', 'filters'] };
