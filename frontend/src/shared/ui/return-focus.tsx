import { type RefObject, useEffect, useRef, useState } from 'react';

const LAYERS = '[role="menu"], [role="listbox"], [role="dialog"], [role="alertdialog"]';

/** The one that has the focus and, when it is inside a menu or a window, what opened that one. */
function focusedNow(): HTMLElement[] {
  const found: HTMLElement[] = [];
  let element: Element | null = document.activeElement;
  while (element instanceof HTMLElement && element !== document.body && !found.includes(element)) {
    found.push(element);
    const layer = element.closest(LAYERS);
    element = layer?.id ? document.querySelector(`[aria-controls="${layer.id}"]`) : null;
  }
  return found;
}

/** Has to be inside the window: it is drawn before the window takes the focus. */
export function RememberFocus({ openersRef }: { openersRef: RefObject<HTMLElement[]> }) {
  const [openers] = useState(focusedNow);
  useEffect(() => {
    openersRef.current = openers;
  }, [openersRef, openers]);
  return null;
}

/**
 * Gives the focus back to whoever opened a window. Radix only knows a trigger
 * of its own, and a window opened by a state has none: the focus would go to
 * the start of the page.
 */
export function useReturnFocus(onCloseAutoFocus?: (event: Event) => void) {
  const openers = useRef<HTMLElement[]>([]);
  const giveBack = (event: Event) => {
    onCloseAutoFocus?.(event);
    // Somebody already chose where it goes.
    if (event.defaultPrevented) return;
    if (document.activeElement && document.activeElement !== document.body) return;
    for (const element of [...openers.current, document.getElementById('main-content')]) {
      if (!element?.isConnected) continue;
      element.focus({ preventScroll: true });
      if (document.activeElement !== element) continue;
      event.preventDefault();
      return;
    }
  };
  return { openers, giveBack };
}
