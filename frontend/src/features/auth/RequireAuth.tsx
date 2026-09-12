import { useState } from 'react';
import { Navigate, Outlet, useLocation } from 'react-router';
import { enteredDemo, useSessionStore } from './session-store';

export function useAuthGuard() {
  const phase = useSessionStore((state) => state.phase);
  return {
    phase,
    isAuthed: phase === 'authed',
    isResolving: phase === 'resolving',
  };
}

/**
 * Route guard for the studio shell. App.tsx already gates on `resolving`
 * before mounting the router; the null branch here covers phase flips while
 * navigated (e.g. the 401 funnel dropping the session mid-flight).
 */
export function RequireAuth() {
  const location = useLocation();
  const sessionId = useSessionStore((state) => state.sessionId);
  const [entrySession] = useState(sessionId);
  const { isAuthed, isResolving } = useAuthGuard();

  if (isResolving) return null;
  if (!isAuthed) {
    // An anonymous deep link can resume after login. An ended session must
    // not hand its editor URL (which may encode a question) to the next person.
    const state = sessionId === entrySession ? { from: location.pathname + location.search } : null;
    return <Navigate to={enteredDemo() ? '/demo' : '/login'} replace state={state} />;
  }
  return <Outlet key={sessionId} />;
}
