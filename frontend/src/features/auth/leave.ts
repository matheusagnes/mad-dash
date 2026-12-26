import { sessionRevision } from '@/lib/session-lifecycle';
import { authApi } from './api';
import { useSessionStore } from './session-store';

/** Ends the session here, and then in the provider that it began with, when it has where to. */
export async function leave(): Promise<void> {
  const revision = sessionRevision();
  // It may be over on the server already, and has to end in the browser anyway.
  const left = await authApi.logout().catch(() => null);
  if (sessionRevision() !== revision) return;
  useSessionStore.getState().clearSession();
  if (left) window.location.assign(left.providerUrl);
}
