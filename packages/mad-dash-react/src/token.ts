/**
 * Token plumbing shared by the component and the `useMadDashToken` hook.
 *
 * A mad-dash embed token is a short-lived HS256 JWT minted server-side by
 * `POST /api/v1/dashboards/{ulid}/embed-token`. The host never sees the
 * signing secret, but the payload is plain base64url, so the SDK can read the
 * `exp` claim to schedule its own refresh without the caller having to thread
 * a ttl through by hand.
 */

/** Everything a token provider may hand back. A bare string is also accepted. */
export interface MadDashTokenResult {
  token: string;
  /** Seconds until expiry — the `expiresIn` field of the mint endpoint. */
  expiresIn?: number;
  /** Alias for `expiresIn`; the bridge calls the same value `ttl`. */
  ttl?: number;
  /** Absolute expiry (ISO 8601) — the `expiresAt` field of the mint endpoint. */
  expiresAt?: string;
}

/** Context handed to a token provider so it can mint a correctly scoped token. */
export interface MadDashTokenContext {
  /** Dashboard ULID the token must be scoped to. */
  dashboard: string;
  /**
   * Locked parameters the host wants applied. These must be minted INTO the
   * token (`params` on the mint endpoint) — the iframe has no message that
   * accepts params at runtime, by design: locked params are the row-level
   * security primitive and must not be settable from the browser.
   */
  params?: Record<string, string>;
}

export type MadDashTokenProvider = (
  context: MadDashTokenContext,
) => Promise<string | MadDashTokenResult> | string | MadDashTokenResult;

/** What the provider of a timeline gets. There is nothing to lock: a timeline has no filters. */
export interface MadDashTimelineTokenContext {
  timeline: string;
}

export type MadDashTimelineTokenProvider = (
  context: MadDashTimelineTokenContext,
) => Promise<string | MadDashTokenResult> | string | MadDashTokenResult;

/** What the SDK carries internally once a provider result is normalized. */
export interface ResolvedToken {
  token: string;
  /** Seconds of remaining life, best effort. */
  ttl: number;
}

/** Fallback lifetime when neither the caller nor the JWT tells us better. */
export const DEFAULT_TTL_SECONDS = 600;

/** Refresh once this fraction of the lifetime has been spent. */
export const REFRESH_AT_FRACTION = 0.8;

/** Never schedule a refresh tighter than this (guards absurdly small ttls). */
export const MIN_REFRESH_DELAY_MS = 1000;

function decodeBase64Url(segment: string): string | null {
  const padded = segment.replace(/-/g, '+').replace(/_/g, '/');
  const withPad = padded + '='.repeat((4 - (padded.length % 4)) % 4);
  try {
    if (typeof atob === 'function') return atob(withPad);
    // Node without atob (very old runtimes) — Buffer is present there.
    const B = (globalThis as { Buffer?: { from(s: string, e: string): { toString(e: string): string } } })
      .Buffer;
    if (B) return B.from(withPad, 'base64').toString('binary');
  } catch {
    return null;
  }
  return null;
}

/**
 * Read the `exp` claim (unix seconds) out of a JWT without verifying it.
 * Verification is the server's job; the host only needs the clock.
 */
export function readJwtExp(token: string): number | null {
  const parts = token.split('.');
  if (parts.length !== 3) return null;
  const json = decodeBase64Url(parts[1]!);
  if (!json) return null;
  try {
    const claims = JSON.parse(json) as { exp?: unknown };
    return typeof claims.exp === 'number' && Number.isFinite(claims.exp) ? claims.exp : null;
  } catch {
    return null;
  }
}

/**
 * Best-effort remaining lifetime, in seconds, in precedence order:
 * explicit `expiresIn`/`ttl` → `expiresAt` → the JWT's own `exp` → default.
 */
export function resolveTtl(result: string | MadDashTokenResult): number {
  if (typeof result !== 'string') {
    const explicit = result.expiresIn ?? result.ttl;
    if (typeof explicit === 'number' && explicit > 0) return explicit;
    if (result.expiresAt) {
      const at = Date.parse(result.expiresAt);
      if (Number.isFinite(at)) {
        const remaining = Math.floor((at - Date.now()) / 1000);
        if (remaining > 0) return remaining;
      }
    }
  }
  const token = typeof result === 'string' ? result : result.token;
  const exp = readJwtExp(token);
  if (exp !== null) {
    const remaining = Math.floor(exp - Date.now() / 1000);
    if (remaining > 0) return remaining;
  }
  return DEFAULT_TTL_SECONDS;
}

/** Collapse whatever a provider returned into `{token, ttl}`. */
export function normalizeToken(result: string | MadDashTokenResult): ResolvedToken {
  const token = typeof result === 'string' ? result : result.token;
  return { token, ttl: resolveTtl(result) };
}

/** Milliseconds to wait before refreshing a token with the given lifetime. */
export function refreshDelayMs(ttl: number): number {
  return Math.max(Math.floor(ttl * REFRESH_AT_FRACTION * 1000), MIN_REFRESH_DELAY_MS);
}
