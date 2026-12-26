// Shared host↔iframe postMessage contract (mad-dash embed).
//
// Versioned (v:1). The browser only shows the iframe in an allowed site, and the server
// checks the site again for the dashboard. The embed token arrives
// ONLY via postMessage (never in the iframe URL) and lives in memory. No
// React here — pure message types + guards.
//
// Trimmed from the reference chat protocol: Envelope v1, host:init/theme/token
// kept; outbound renamed chat:* → embed:*; chat-specific messages dropped
// (host:prompt/command/profile/db-result, chat:state/action/close/db-command).

import { PROTOCOL_VERSION } from './origin';
import type { ThemeConfig } from '../blocks/types';

export { PROTOCOL_VERSION };

export interface Envelope {
  v: typeof PROTOCOL_VERSION;
  /** Optional correlation id for request/response style messages. */
  id?: string;
}

/** Session context the host injects on init (credentials never in the URL). */
export interface HostSession {
  /** Base URL of the embed API (e.g. https://host/api/embed/v1). */
  apiBase?: string;
  /** ULID of the dashboard this embed renders. */
  dashboardUlid?: string;
  /** ULID of the timeline that it renders, in place of a dashboard. */
  timelineUlid?: string;
  /** Short, rotatable embed JWT used as Bearer. Memory only. */
  token?: string;
  /** Seconds until the token expires (host refreshes via host:token, ttl-60s). */
  ttl?: number;
}

/* ── Host → iframe (inbound) ─────────────────────────────── */
export type HostInit = Envelope & {
  type: 'host:init';
  session?: HostSession;
  theme?: ThemeConfig;
  locale?: string;
  filters?: HostFilterValues;
  hooks?: HostHooks;
  /** The tab that opens first, by its id or its name. */
  tab?: string;
};

/** What the page does in place of the iframe. The token has to be given `hooks`. */
export interface HostHooks {
  /** Tells what was clicked: `also`, besides what the card does, or `only`. */
  clicks?: 'also' | 'only';
  /** A link of the dashboard is told with embed:navigate, and not opened. */
  links?: boolean;
  /** What a card without rows shows. The picture is a data: address. */
  noData?: { image?: string; text?: string };
}
export type HostHooksMessage = Envelope & { type: 'host:hooks'; hooks: HostHooks };
export type HostTheme = Envelope & { type: 'host:theme'; theme: ThemeConfig };
export type HostToken = Envelope & { type: 'host:token'; token: string; ttl?: number };

/**
 * Values for some of the filters, by their keys. Null goes back to the published value. The
 * others stay as they are. A filter that the token locks is refused with embed:error.
 */
export type HostFilterValues = Record<
  string,
  string | number | boolean | null | Array<string | number | boolean>
>;
export type HostFilters = Envelope & { type: 'host:filters'; filters: HostFilterValues };

/** Who the person is, for the pages of the product (inside.html). */
export type HostEnter = Envelope & {
  type: 'host:enter';
  /** What the server of the page signed. It works once. */
  jwt: string;
  dashboard?: string;
  theme?: ThemeConfig;
  locale?: string;
};

export type InboundMessage =
  HostInit | HostTheme | HostToken | HostFilters | HostHooksMessage | HostEnter;

/* ── iframe → host (outbound) ────────────────────────────── */
export type EmbedReady = Envelope & { type: 'embed:ready'; capabilities: string[] };
/** The dashboard, the card or the timeline is on the screen. Each card may still be loading. */
export type EmbedLoaded = Envelope & { type: 'embed:loaded'; name: string };
export type EmbedResize = Envelope & { type: 'embed:resize'; height: number; width?: number };
/** Drill-down to another dashboard is delegated to the host (the iframe never
 *  navigates cross-dashboard on its own — token scope decides). */
export type EmbedNavigate = Envelope & {
  type: 'embed:navigate';
  target: { dashboard?: string; url?: string; params?: Record<string, unknown> };
};
export type EmbedError = Envelope & { type: 'embed:error'; code: string; message: string };
/** A point that was clicked: its groups in their order, and the metric. */
export type EmbedClick = Envelope & {
  type: 'embed:click';
  card: { ulid: string; name: string };
  label: string;
  values: Array<string | number | boolean | null>;
  metric?: string;
};
/** Filter values currently applied inside the embed (host-side observability). */
export type EmbedFilter = Envelope & { type: 'embed:filter'; filters: Record<string, unknown> };

/** The session of the person ends soon, or did: the page has to say again who they are. */
export type EmbedRenew = Envelope & { type: 'embed:renew' };

export type OutboundMessage =
  | EmbedReady
  | EmbedLoaded
  | EmbedResize
  | EmbedNavigate
  | EmbedError
  | EmbedFilter
  | EmbedClick
  | EmbedRenew;

export type OutboundInput =
  | Omit<EmbedReady, 'v'>
  | Omit<EmbedLoaded, 'v'>
  | Omit<EmbedResize, 'v'>
  | Omit<EmbedNavigate, 'v'>
  | Omit<EmbedError, 'v'>
  | Omit<EmbedFilter, 'v'>
  | Omit<EmbedClick, 'v'>
  | Omit<EmbedRenew, 'v'>;

/**
 * Validate an inbound MessageEvent: version guard + `host:` prefix. Origin
 * checking is the caller's responsibility (it needs `event.origin`).
 */
export function parseInbound(data: unknown): InboundMessage | null {
  if (!data || typeof data !== 'object') return null;
  const m = data as Record<string, unknown>;
  if (m.v !== PROTOCOL_VERSION) return null;
  if (typeof m.type !== 'string' || !m.type.startsWith('host:')) return null;
  return m as unknown as InboundMessage;
}

/** Post an outbound message to the (locked) host origin. */
export function send(msg: OutboundInput, targetOrigin: string): void {
  if (typeof window === 'undefined' || window.parent === window) return;
  const full = { v: PROTOCOL_VERSION, ...msg } as OutboundMessage;
  window.parent.postMessage(full, targetOrigin);
}
