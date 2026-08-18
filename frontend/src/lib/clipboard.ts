import { useCallback, useEffect, useRef, useState } from 'react';

/**
 * Copy-to-clipboard with inline confirmation.
 *
 * Extracted from the three ad-hoc call sites that grew independently
 * (EmbedModal, PublicLinkSection, MessageBubble) — two of which reported
 * failure differently and one of which swallowed it. The inline `copied` flag
 * is the pattern worth keeping: a toast for "copied" is noise next to the
 * button you just pressed.
 */
export function useCopy(resetMs = 1500): {
  copied: boolean;
  copy: (text: string) => Promise<boolean>;
} {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | null>(null);

  // A copy right before unmount would otherwise set state on a dead component.
  useEffect(() => () => {
    if (timer.current !== null) window.clearTimeout(timer.current);
  }, []);

  const copy = useCallback(
    async (text: string) => {
      try {
        await navigator.clipboard.writeText(text);
        setCopied(true);
        if (timer.current !== null) window.clearTimeout(timer.current);
        timer.current = window.setTimeout(() => setCopied(false), resetMs);

        return true;
      } catch {
        // The caller decides whether a failure deserves a toast; some copies
        // are convenience and some are the only way to get the value.
        return false;
      }
    },
    [resetMs],
  );

  return { copied, copy };
}
