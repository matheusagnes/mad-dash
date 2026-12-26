import { useCallback, useEffect } from 'react';
import { useUiStore } from '@/app/ui-store';

/** The whole screen for a dashboard, without the menus of the studio, until Esc. */
export function usePresenting() {
  const presenting = useUiStore((s) => s.presenting);
  const setPresenting = useUiStore((s) => s.setPresenting);

  const start = () => {
    setPresenting(true);
    // A phone may not have it, and then the dashboard fills the window.
    document.documentElement.requestFullscreen?.().catch(() => undefined);
  };
  const stop = useCallback(() => {
    setPresenting(false);
    if (document.fullscreenElement) void document.exitFullscreen().catch(() => undefined);
  }, [setPresenting]);

  useEffect(() => {
    if (!presenting) return;
    const onChange = () => {
      if (!document.fullscreenElement) setPresenting(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) stop();
    };
    document.addEventListener('fullscreenchange', onChange);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('fullscreenchange', onChange);
      document.removeEventListener('keydown', onKey);
    };
  }, [presenting, setPresenting, stop]);
  useEffect(() => stop, [stop]);

  return { presenting, start, stop };
}
