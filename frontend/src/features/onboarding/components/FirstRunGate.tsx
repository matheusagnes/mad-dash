/**
 * Sends a brand-new member to /primeiros-passos exactly once.
 *
 * "Exactly once" is enforced SERVER-side (`startedAt` on the onboarding row),
 * not by a localStorage flag: a flag would re-nag on another browser, and
 * would keep nagging a user who cleared their storage. The client only adds
 * the two conditions a server cannot know:
 *
 *   - the user is on their LANDING route (`/` or `/dashboards`). Deep-linking
 *     into a dashboard someone shared must never be hijacked by a wizard;
 *   - the redirect has not already happened in this mount, so the flow's own
 *     "pular" cannot bounce the user straight back into it.
 *
 * Renders nothing.
 */
import { useEffect, useRef } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useOnboarding } from '../queries';

/** Routes a session can legitimately be interrupted on. */
const LANDING_PATHS = ['/', '/home', '/dashboards'];

export function FirstRunGate() {
  const navigate = useNavigate();
  const location = useLocation();
  const snapshot = useOnboarding();
  const redirected = useRef(false);

  const shouldPrompt = snapshot.data?.shouldPrompt === true;
  const onLanding = LANDING_PATHS.includes(location.pathname);

  useEffect(() => {
    if (redirected.current || !shouldPrompt || !onLanding) return;
    redirected.current = true;
    void navigate('/primeiros-passos', { replace: true });
  }, [navigate, onLanding, shouldPrompt]);

  return null;
}
