import { Navigate, Outlet, useLocation } from 'react-router';
import { useSessionStore } from './session-store';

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
  const { isAuthed, isResolving } = useAuthGuard();

  if (isResolving) return null;
  if (!isAuthed) {
    return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />;
  }
  return <Outlet />;
}
