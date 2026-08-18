import { useEffect } from 'react';
import { RouterProvider } from 'react-router/dom';
import { RouteFallback } from '@/app/layouts/RouteFallback';
import { router } from '@/app/router';
import { useSessionStore } from '@/features/auth/session-store';

/**
 * Boot-phase gate: `resolving` (token being validated) shows the splash;
 * once the phase settles the router mounts — `authed` reaches the studio
 * shell, `unauthed` is redirected to /login by RequireAuth.
 */
export default function App() {
  const phase = useSessionStore((state) => state.phase);
  const bootstrap = useSessionStore((state) => state.bootstrap);

  useEffect(() => {
    void bootstrap();
  }, [bootstrap]);

  if (phase === 'resolving') {
    return <RouteFallback />;
  }

  return <RouterProvider router={router} />;
}
