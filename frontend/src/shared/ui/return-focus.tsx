import { useLayoutEffect, useRef, type RefObject } from 'react';

/** What had the focus, or the button of the menu that had it, which closes with it. */
function focused(): HTMLElement | null {
  const element = document.activeElement;
  const menu = element?.closest('[role="menu"]')?.getAttribute('aria-labelledby');
  const from = menu ? document.getElementById(menu) : element;

  return from instanceof HTMLElement && from !== document.body ? from : null;
}

/** The first thing inside of an overlay, so that it runs before anything there takes the focus. */
function Opening({ from }: { from: RefObject<HTMLElement | null> }) {
  useLayoutEffect(() => {
    from.current ??= focused();
  }, [from]);

  return null;
}

/**
 * Gives the focus back to what opened an overlay. Radix only does it for its own Trigger, and most
 * of ours are opened by a state: whoever uses the keyboard would start again at the top of the page.
 */
export function useReturnFocus(onCloseAutoFocus?: (event: Event) => void) {
  const from = useRef<HTMLElement | null>(null);

  return {
    opening: <Opening from={from} />,
    onCloseAutoFocus: (event: Event) => {
      const element = from.current;
      from.current = null;
      onCloseAutoFocus?.(event);
      if (event.defaultPrevented || !element?.isConnected) return;
      event.preventDefault();
      element.focus({ preventScroll: true });
    },
  };
}
