/**
 * Host side of the mad-dash embed bridge (postMessage, Envelope v1).
 *
 * This is a dependency-free mirror of the iframe-side contract that lives in
 * the product at `frontend/src/shared/bridge/protocol.ts`. It is intentionally
 * kept in sync by hand: the SDK ships to third-party hosts, so it cannot
 * import from the app source tree.
 *
 * Direction of travel:
 *   iframe → host : embed:ready, embed:loaded, embed:resize, embed:error, embed:filter, embed:navigate, embed:click, embed:renew
 *   host → iframe : host:init, host:theme, host:token, host:filters, host:hooks, host:enter
 *
 * `useHostBridge` in the product takes only those and drops everything else. The SDK therefore never invents a message the iframe
 * would silently ignore.
 */

/** Bridge protocol version. Both sides drop envelopes whose `v` differs. */
export const PROTOCOL_VERSION = 1 as const;

/** Theme the host pushes down; the embed maps it to `data-theme` + `--accent`. */
export interface MadDashTheme {
  mode?: 'light' | 'dark';
  /** Any CSS color. Everything accent-ish in the embed derives from it. */
  accent?: string;
}

/**
 * Session context injected on init. Credentials never travel in the iframe
 * URL — only in this payload.
 */
export interface HostSession {
  /** Embed API base, e.g. `https://dash.example.com/api/embed/v1`. */
  apiBase: string;
  /** ULID of the dashboard to render. */
  dashboardUlid?: string;
  /** ULID of the timeline to render, in place of a dashboard. */
  timelineUlid?: string;
  /** Short-lived embed JWT, of only that dashboard or timeline. Memory only, on both sides. */
  token: string;
  /** Seconds until the token expires; the host refreshes before that. */
  ttl?: number;
}

/* ── host → iframe ─────────────────────────────────────────── */

export interface HostInit {
  v: typeof PROTOCOL_VERSION;
  type: 'host:init';
  session: HostSession;
  theme?: MadDashTheme;
  locale?: string;
  filters?: MadDashFilters;
  hooks?: MadDashHooks;
}

/** What the page does in place of the iframe. The token has to be given `hooks`. */
export interface MadDashHooks {
  /** Tells what was clicked: `also`, besides what the card does, or `only`. */
  clicks?: 'also' | 'only';
  /** A link of the dashboard goes to `onNavigate`, and is not opened. */
  links?: boolean;
  /** What a card without rows shows. The picture is a `data:image/…;base64` address. */
  noData?: { image?: string; text?: string };
}

export interface HostHooks {
  v: typeof PROTOCOL_VERSION;
  type: 'host:hooks';
  hooks: MadDashHooks;
}

export interface HostTheme {
  v: typeof PROTOCOL_VERSION;
  type: 'host:theme';
  theme: MadDashTheme;
}

export interface HostToken {
  v: typeof PROTOCOL_VERSION;
  type: 'host:token';
  token: string;
  ttl?: number;
}

/**
 * Values for the filters of the dashboard, by their keys. Null is the published value. The token
 * says which ones may change: the others are refused with `filter.refused`.
 */
export type MadDashFilters = Record<
  string,
  string | number | boolean | null | Array<string | number | boolean>
>;

export interface HostFilters {
  v: typeof PROTOCOL_VERSION;
  type: 'host:filters';
  filters: MadDashFilters;
}

/** Who the person is, for the pages of the product. The iframe asks for it with `embed:renew`. */
export interface HostEnter {
  v: typeof PROTOCOL_VERSION;
  type: 'host:enter';
  /** What the server of the page signed. It works once. */
  jwt: string;
  /** What opens first. Without it, the list of what the person sees. */
  dashboard?: string;
  theme?: MadDashTheme;
  locale?: string;
}

export type OutboundMessage =
  HostInit | HostTheme | HostToken | HostFilters | HostHooks | HostEnter;

/**
 * An outbound message before the envelope version is stamped on.
 * Spelled out per member rather than `Omit<OutboundMessage, 'v'>`, because
 * `Omit` over a union collapses to the keys common to every member.
 */
export type OutboundInput =
  | Omit<HostInit, 'v'>
  | Omit<HostTheme, 'v'>
  | Omit<HostToken, 'v'>
  | Omit<HostFilters, 'v'>
  | Omit<HostHooks, 'v'>
  | Omit<HostEnter, 'v'>;

/* ── iframe → host ─────────────────────────────────────────── */

export interface EmbedReady {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:ready';
  capabilities: string[];
}

/** The dashboard is on the screen. Its cards may still be loading. */
export interface EmbedLoaded {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:loaded';
  name: string;
}

export interface EmbedResize {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:resize';
  height: number;
  width?: number;
}

export interface EmbedError {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:error';
  code: string;
  message: string;
}

export interface EmbedFilter {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:filter';
  filters: Record<string, unknown>;
}

export interface EmbedNavigate {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:navigate';
  target: {
    dashboard?: string;
    url?: string;
    params?: Record<string, unknown>;
  };
}

/** A point that somebody clicked on. */
export interface MadDashClick {
  card: { ulid: string; name: string };
  /** What the reader calls the point. Empty for all of the card. */
  label: string;
  /** The value of each group of the point, in the order of the card. */
  values: Array<string | number | boolean | null>;
  /** The metric that was clicked, when it is one. */
  metric?: string;
}

export interface EmbedClick extends MadDashClick {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:click';
}

/** The session of the person ends soon, or did. */
export interface EmbedRenew {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:renew';
}

export type InboundMessage =
  | EmbedReady
  | EmbedLoaded
  | EmbedResize
  | EmbedError
  | EmbedFilter
  | EmbedNavigate
  | EmbedClick
  | EmbedRenew;

/**
 * The error code the embed store emits when a render comes back 401. It is
 * the SDK's cue to refresh the token out of band — see EmbedHost.
 */
export const TOKEN_EXPIRED_CODE = 'token.expired';

/**
 * Validate an inbound event payload: version guard + `embed:` prefix.
 * Origin/source checking is the caller's job (it needs the MessageEvent).
 */
export function parseInbound(data: unknown): InboundMessage | null {
  if (!data || typeof data !== 'object') return null;
  const m = data as Record<string, unknown>;
  if (m.v !== PROTOCOL_VERSION) return null;
  if (typeof m.type !== 'string' || !m.type.startsWith('embed:')) return null;
  return m as unknown as InboundMessage;
}
