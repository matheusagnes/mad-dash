import { useEffect } from 'react';

/** Keeps the screen on. The browser drops it when the page is hidden, so it is asked for again. */
export function useAwake() {
  useEffect(() => {
    let lock: WakeLockSentinel | undefined;
    let isOver = false;
    const ask = () => {
      if (document.hidden) return;
      // A browser without it, or on a low battery, leaves this to the settings of the TV.
      navigator.wakeLock
        ?.request('screen')
        .then((given) => {
          if (isOver) void given.release();
          else lock = given;
        })
        .catch(() => undefined);
    };
    ask();
    document.addEventListener('visibilitychange', ask);
    return () => {
      isOver = true;
      document.removeEventListener('visibilitychange', ask);
      void lock?.release();
    };
  }, []);
}
