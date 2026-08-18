/**
 * 401/419 funnel — a tiny pub/sub decoupling the HTTP layer from the session
 * store (avoids a circular import: http.ts notifies, session-store listens
 * and flips the boot phase to `unauthed`).
 *
 * M0 stub: single listener set, no queueing. Later milestones may extend it
 * with token-refresh semantics.
 */

export interface AuthErrorEvent {
  status: number;
  code: string;
}

type AuthErrorListener = (event: AuthErrorEvent) => void;

const listeners = new Set<AuthErrorListener>();

/** Register a listener; returns an unsubscribe function. */
export function onAuthError(listener: AuthErrorListener): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** Called by the HTTP layer whenever the API answers 401/419. */
export function notifyAuthError(event: AuthErrorEvent): void {
  for (const listener of listeners) listener(event);
}

/** Statuses that mean "session is gone" (unauthenticated / CSRF expired). */
export function isAuthStatus(status: number): boolean {
  return status === 401 || status === 419;
}
