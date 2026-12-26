import { create } from 'zustand';
import type { DemoStatus } from '@/features/demo/api';
import { queryClient } from '@/app/query-client';
import { organizationsApi } from '@/features/organizations/api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from '@/features/organizations/queries';
import { onAuthError } from '@/lib/auth-error';
import { rememberTeam } from '@/shared/team-browser';
import { ApiError, setOrganizationGetter, setTokenGetter } from '@/lib/http';
import { advanceSession, assertSession, sessionRevision } from '@/lib/session-lifecycle';

/**
 * Session store — token lives in MEMORY, mirrored to sessionStorage so a
 * reload within the tab survives. NEVER localStorage (XSS blast radius:
 * a persistent token across every tab, forever).
 */
const TOKEN_STORAGE_KEY = 'md.session.token';
const ORGANIZATION_STORAGE_KEY = 'md.session.organization';

/**
 * The page inside of another system may share this browser with a studio of the same person, or
 * of somebody else. It keeps nothing, and reads nothing that the studio kept.
 */
let isKept = true;
export function keepNothing(): void {
  isKept = false;
  useSessionStore.setState({ token: null, organizationUlid: null });
}

function readOrganization(): string | null {
  try {
    return sessionStorage.getItem(ORGANIZATION_STORAGE_KEY);
  } catch {
    return null;
  }
}

function writeOrganization(ulid: string | null): void {
  if (!isKept) return;
  try {
    if (ulid === null) sessionStorage.removeItem(ORGANIZATION_STORAGE_KEY);
    else sessionStorage.setItem(ORGANIZATION_STORAGE_KEY, ulid);
  } catch {
    /* The selection still works in memory. */
  }
}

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

/** Remove server data and tab scratch work before another principal can mount. */
function forgetSession(): number {
  const revision = advanceSession();
  queryClient.clear();
  if (!isKept) return revision;
  for (const key of [
    'md.assistant.conversation',
    'md.explore.question',
    'md.explore.handoff',
    'md.sqlHistory',
    'md.session.customer',
  ]) {
    try {
      sessionStorage.removeItem(key);
    } catch {
      /* Storage may be unavailable. */
    }
  }
  // Legacy SQL history had no owner. Never restore it for a subsequent user.
  try {
    localStorage.removeItem('md.sqlHistory');
  } catch {
    /* Storage may be unavailable. */
  }
  return revision;
}

export type BootPhase = 'resolving' | 'authed' | 'unauthed';

export interface SessionUser {
  ulid: string;
  name: string;
  email: string;
  locale?: string;
  demo?: DemoStatus;
}

interface SessionState {
  phase: BootPhase;
  sessionId: number;
  user: SessionUser | null;
  token: string | null;
  organizationUlid: string | null;
  /** The server ended it, so the sign-in page has something to explain. */
  ended: boolean;
  chooseOrganization: (ulid: string) => Promise<void>;
  setSession: (user: SessionUser, token: string, phase?: 'authed' | 'resolving') => void;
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
  if (!isKept) return;
  try {
    if (token === null) sessionStorage.removeItem(TOKEN_STORAGE_KEY);
    else sessionStorage.setItem(TOKEN_STORAGE_KEY, token);
  } catch {
    // Storage unavailable (private mode / iframe) — memory-only session.
  }
}

// Single-flight guard: StrictMode double-invokes effects, and bootstrap must
// hit /auth/me exactly once.
let bootstrapFlight: { revision: number; promise: Promise<void> } | null = null;

export const useSessionStore = create<SessionState>()((set, get) => ({
  phase: 'resolving',
  sessionId: sessionRevision(),
  user: null,
  token: readStoredToken(),
  organizationUlid: readOrganization(),
  ended: false,

  chooseOrganization: async (ulid) => {
    const revision = sessionRevision();
    const membership = await organizationsApi.membershipIn(ulid);
    assertSession(revision);
    if (
      !membership.organizations.some(
        (organization) => organization.ulid === ulid && organization.current,
      )
    ) {
      throw new ApiError(403, 'auth.forbidden', 'Workspace selection was not acknowledged.');
    }
    rememberTeam(ulid);
    if (get().organizationUlid === ulid) {
      queryClient.setQueryData(organizationKeys.membership(), membership);
      return;
    }
    const sessionId = forgetSession();
    writeOrganization(ulid);
    set({ user: membership.user, organizationUlid: ulid, sessionId });
    queryClient.setQueryData(organizationKeys.membership(), membership);
  },

  setSession: (user, token, phase = 'authed') => {
    writeOrganization(null);
    writeStoredToken(token);
    try {
      if (user.demo) sessionStorage.setItem('md.demo.entry', '1');
      else sessionStorage.removeItem('md.demo.entry');
    } catch {
      /* Memory-only session. */
    }
    const sessionId = forgetSession();
    set({ user, token, sessionId, phase, organizationUlid: null, ended: false });
  },

  clearSession: () => {
    writeOrganization(null);
    writeStoredToken(null);
    const sessionId = forgetSession();
    set({ user: null, token: null, sessionId, phase: 'unauthed', organizationUlid: null });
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
    writeOrganization(null);
    writeStoredToken(token);
    const revision = forgetSession();
    set({ token, user: null, sessionId: revision, phase: 'resolving', organizationUlid: null });

    try {
      const user = await fetchMe();
      assertSession(revision);
      set({ user, phase: 'authed' });
    } catch (error) {
      if (sessionRevision() === revision) get().clearSession();
      throw error;
    }
  },

  bootstrap: () => {
    const revision = sessionRevision();
    if (bootstrapFlight?.revision === revision) return bootstrapFlight.promise;
    const promise = (async () => {
      const { token, phase } = get();
      if (phase === 'authed') return;
      if (!token) {
        set({ phase: 'unauthed' });
        return;
      }
      try {
        const user = await fetchMe();
        assertSession(revision);
        set({ user, phase: 'authed' });
      } catch {
        if (sessionRevision() === revision) get().clearSession();
      }
    })();
    bootstrapFlight = { revision, promise };
    return promise;
  },
}));

// The HTTP layer pulls the Bearer token straight from this store.
setTokenGetter(() => useSessionStore.getState().token);
setOrganizationGetter(() => useSessionStore.getState().organizationUlid);

// 401/419 funnel: any request bouncing on auth drops the session, which
// flips the boot gate to `unauthed` and the router redirects to /login.
onAuthError(() => {
  const store = useSessionStore.getState();
  if (store.phase === 'unauthed') return;
  store.clearSession();
  useSessionStore.setState({ ended: true });
});

export function enteredDemo(): boolean {
  try {
    return sessionStorage.getItem('md.demo.entry') === '1';
  } catch {
    return false;
  }
}
