import { useCallback, useSyncExternalStore } from 'react';

/** The width under which Tailwind's `sm:` does not hold. */
export const PHONE = '(max-width: 639px)';

export function useMediaQuery(query: string): boolean {
  const listen = useCallback(
    (changed: () => void) => {
      const media = window.matchMedia?.(query);
      media?.addEventListener('change', changed);
      return () => media?.removeEventListener('change', changed);
    },
    [query],
  );
  return useSyncExternalStore(listen, () => window.matchMedia?.(query).matches ?? false);
}
