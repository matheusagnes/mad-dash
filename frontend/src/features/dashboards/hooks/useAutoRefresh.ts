// Per-dashboard auto-refresh: fires `onTick` every `intervalS` seconds while
// the document is VISIBLE.
//
// The visibility rule is the whole point. A background tab that keeps polling
// spends the viewer's database quota on renders nobody is looking at, and the
// pile of queued refetches lands all at once when they come back. So: hidden
// pauses the timer, and becoming visible fires ONE immediate tick (the data on
// screen is stale by definition) before restarting the interval — which is
// also what makes "I switched back and it was up to date" true.
import { useEffect, useRef } from 'react';

/** Seconds offered in the UI. `null` = off. Mirrors the server whitelist. */
export const REFRESH_INTERVALS = [30, 60, 300, 900, 1800] as const;

export type RefreshInterval = (typeof REFRESH_INTERVALS)[number];

export function useAutoRefresh(intervalS: number | null | undefined, onTick: () => void): void {
  // The callback is read through a ref so a new closure each render never
  // restarts the timer (that would keep pushing the next tick forever).
  // Written in an effect, not during render — refs are not render output.
  const tick = useRef(onTick);
  useEffect(() => {
    tick.current = onTick;
  });

  useEffect(() => {
    if (!intervalS || intervalS <= 0) return;

    let timer: ReturnType<typeof setInterval> | null = null;

    const stop = () => {
      if (timer !== null) clearInterval(timer);
      timer = null;
    };

    const start = () => {
      stop();
      timer = setInterval(() => tick.current(), intervalS * 1000);
    };

    const onVisibility = () => {
      if (document.hidden) {
        stop();
        return;
      }
      tick.current(); // catch up on what was missed while hidden
      start();
    };

    if (!document.hidden) start();
    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      stop();
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [intervalS]);
}
