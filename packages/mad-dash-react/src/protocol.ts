/**
 * Host side of the mad-dash embed bridge (postMessage, Envelope v1).
 *
 * This is a dependency-free mirror of the iframe-side contract that lives in
 * the product at `frontend/src/shared/bridge/protocol.ts`. It is intentionally
 * kept in sync by hand: the SDK ships to third-party hosts, so it cannot
 * import from the app source tree.
 *
 * Direction of travel:
 *   iframe → host : embed:ready, embed:resize, embed:error, embed:filter, embed:navigate
 *   host → iframe : host:init, host:theme, host:token
 *
 * Only those three inbound types exist — `useHostBridge` in the product
 * dispatches exactly `host:init` / `host:theme` / `host:token` and drops
 * everything else. The SDK therefore never invents a message the iframe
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
  dashboardUlid: string;
  /** Short-lived, dashboard-scoped embed JWT. Memory only, on both sides. */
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

export type OutboundMessage = HostInit | HostTheme | HostToken;

/**
 * An outbound message before the envelope version is stamped on.
 * Spelled out per member rather than `Omit<OutboundMessage, 'v'>`, because
 * `Omit` over a union collapses to the keys common to every member.
 */
export type OutboundInput = Omit<HostInit, 'v'> | Omit<HostTheme, 'v'> | Omit<HostToken, 'v'>;

/* ── iframe → host ─────────────────────────────────────────── */

export interface EmbedReady {
  v: typeof PROTOCOL_VERSION;
  type: 'embed:ready';
  capabilities: string[];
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
  target: { dashboard?: string; url?: string; params?: Record<string, unknown> };
}

export type InboundMessage =
  | EmbedReady
  | EmbedResize
  | EmbedError
  | EmbedFilter
  | EmbedNavigate;

/**
 * The error code the embed store emits when a render comes back 401. It is
 * the SDK's cue to refresh the token out of band — see MadDashDashboard.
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
