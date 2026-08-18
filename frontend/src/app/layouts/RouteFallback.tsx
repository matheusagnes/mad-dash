/**
 * The one spinner the studio boots on.
 *
 * It has two callers, and they are the same moment seen from two sides:
 *
 *  - `App` shows it while the stored token is being validated, before the
 *    router mounts at all;
 *  - the router shows it as its `HydrateFallback` — the element a data router
 *    renders while the FIRST matched route is still resolving. Every studio
 *    route is `lazy`, so that state always exists; without an element for it
 *    React Router logs "No `HydrateFallback` element provided to render during
 *    initial hydration" on every navigation into the studio and falls back to
 *    rendering nothing. Providing the element is the fix — the warning is the
 *    symptom, not the bug.
 */
import { useTranslation } from 'react-i18next';

export function RouteFallback() {
  const { t } = useTranslation();

  return (
    <div className="flex h-screen items-center justify-center bg-background">
      <div
        className="h-8 w-8 animate-spin rounded-full border-[3px] border-primary/20 border-t-primary"
        role="status"
        aria-label={t('common:loading')}
      />
    </div>
  );
}
