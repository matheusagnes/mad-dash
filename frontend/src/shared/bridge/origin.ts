// Shared host↔iframe bridge — protocol version + origin allowlist (pure).
//
// Pure helpers so each app entry reads its OWN build-env allowlist var and
// passes the resolved list in. The iframe NEVER trusts a message whose origin
// is not allowlisted, and never sends to '*' after the handshake.

export const PROTOCOL_VERSION = 1 as const;

/** Parse a comma-separated allowlist env string into trimmed origins. */
export function resolveAllowlist(raw: string | undefined | null): string[] {
  return (raw ?? '')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
}

/**
 * An empty allowlist (dev only) accepts any origin so the local postMessage
 * harness works — the caller is expected to warn so this never ships silently.
 */
export function isAllowedOrigin(origin: string, allowed: string[]): boolean {
  if (allowed.length === 0) return true;
  return allowed.includes(origin);
}
