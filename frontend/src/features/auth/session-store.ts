import { create } from 'zustand';
import { queryClient } from '@/app/query-client';
import { organizationsApi } from '@/features/organizations/api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from '@/features/organizations/queries';
import { onAuthError } from '@/lib/auth-error';
import { setTokenGetter } from '@/lib/http';

/**
 * Session store — token lives in MEMORY, mirrored to sessionStorage so a
 * reload within the tab survives. NEVER localStorage (XSS blast radius:
 * a persistent token across every tab, forever).
 */
const TOKEN_STORAGE_KEY = 'md.session.token';

/**
 * `/auth/me` answers TWO questions — who is signed in (this store) and what
 * role they hold in the current organization (`useCurrentRole`) — so the boot
 * used to fire it twice on every page load. It goes through the query client
 * under the membership key instead: whichever consumer asks first performs the
 * request, the other reads the cache.
 */
async function fetchMe(): Promise<SessionUser> {
  const membership = await queryClient.fetchQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: MEMBERSHIP_STALE_MS,
  });

  return membership.user;
}

/**
 * Signing in or out invalidates the answer: the next `/auth/me` belongs to a
 * different person (or to nobody). Removing rather than invalidating so a
 * signed-out tab holds no membership data at all.
 */
function forgetMembership(): void {
  queryClient.removeQueries({ queryKey: organizationKeys.membership() });
}

export type BootPhase = 'resolving' | 'authed' | 'unauthed';

export interface SessionUser {
  ulid: string;
  name: string;
  email: string;
  locale?: string;
}

interface SessionState {
  phase: BootPhase;
  user: SessionUser | null;
  token: string | null;
  setSession: (user: SessionUser, token: string) => void;
  clearSession: () => void;
  bootstrap: () => Promise<void>;
  adoptToken: (token: string) => Promise<void>;
}

function readStoredToken(): string | null {
  try {
    return sessionStorage.getItem(TOKEN_STORAGE_KEY);
  } catch {
    return null;
  }
}

function writeStoredToken(token: string | null): void {
  try {
    if (token === null) sessionStorage.removeItem(TOKEN_STORAGE_KEY);
    else sessionStorage.setItem(TOKEN_STORAGE_KEY, token);
  } catch {
    // Storage unavailable (private mode / iframe) — memory-only session.
  }
}

// Single-flight guard: StrictMode double-invokes effects, and bootstrap must
// hit /auth/me exactly once.
let bootstrapPromise: Promise<void> | null = null;

export const useSessionStore = create<SessionState>()((set, get) => ({
  phase: 'resolving',
  user: null,
  token: readStoredToken(),

  setSession: (user, token) => {
    writeStoredToken(token);
    forgetMembership();
    set({ user, token, phase: 'authed' });
  },

  clearSession: () => {
    writeStoredToken(null);
    forgetMembership();
    set({ user: null, token: null, phase: 'unauthed' });
  },

  /**
   * Adopts a token handed over OUT of band — today that is the OIDC callback,
   * which drops `#token=…` in the URL fragment because the SPA never took
   * part in the handshake and therefore has no user profile yet.
   *
   * Unlike `bootstrap` this is not single-flight: it is a deliberate,
   * user-initiated sign-in, and it resolves the profile itself so callers can
   * navigate straight into the studio. A rejected token clears the session
   * rather than leaving a half-authenticated state behind.
   */
  adoptToken: async (token: string) => {
    writeStoredToken(token);
    forgetMembership();
    set({ token, user: null, phase: 'resolving' });

    try {
      const user = await fetchMe();
      set({ user, phase: 'authed' });
    } catch (error) {
      get().clearSession();
      throw error;
    }
  },

  bootstrap: () => {
    bootstrapPromise ??= (async () => {
      const { token } = get();
      if (!token) {
        set({ phase: 'unauthed' });
        return;
      }
      try {
        const user = await fetchMe();
        set({ user, phase: 'authed' });
      } catch {
        get().clearSession();
      }
    })();
    return bootstrapPromise;
  },
}));

// The HTTP layer pulls the Bearer token straight from this store.
setTokenGetter(() => useSessionStore.getState().token);

// 401/419 funnel: any request bouncing on auth drops the session, which
// flips the boot gate to `unauthed` and the router redirects to /login.
onAuthError(() => {
  const store = useSessionStore.getState();
  if (store.phase !== 'unauthed') store.clearSession();
});
