import type { NavigateFunction } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import type { DemoStart } from './api';

/** Unmount the old workspace until both the new principal and URL are ready. */
export async function enterDemo(session: DemoStart, navigate: NavigateFunction): Promise<void> {
  useSessionStore.getState().setSession(session.user, session.token, 'resolving');
  const revision = useSessionStore.getState().sessionId;
  await navigate(`/dashboards/${session.demo.dashboardUlid}`, { replace: true });
  if (useSessionStore.getState().sessionId === revision) {
    useSessionStore.setState({ phase: 'authed' });
  }
}
