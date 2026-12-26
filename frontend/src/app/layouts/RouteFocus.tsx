import { useEffect, useRef } from 'react';
import { useLocation, useNavigationType } from 'react-router';

const OVERLAYS = '[role="dialog"], [role="alertdialog"], [role="menu"]';

/** Longest wait for a closed overlay to return focus to its trigger. */
const RETURN_FOCUS_MS = 300;

/** Continue reading in the new page, after any navigation overlay has closed. */
export function RouteFocus() {
  const { pathname } = useLocation();
  const type = useNavigationType();
  const navigation = useRef(type);
  const previousPath = useRef(pathname);
  const hasMoved = useRef(false);

  useEffect(() => {
    navigation.current = type;
  }, [type]);

  useEffect(() => {
    if (previousPath.current === pathname) return;
    previousPath.current = pathname;
    // The address that was opened led to another one: nobody left a page yet.
    if (navigation.current === 'REPLACE' && !hasMoved.current) return;
    hasMoved.current = true;
    let frame = 0;
    let timer = 0;
    // A closed overlay returns focus to its trigger from a timer, so that can
    // happen just AFTER we focused the page and send keyboard users back to
    // the menu. One return per navigation is expected, only if one was open.
    let returnPending = false;
    const stop = () => {
      cancelAnimationFrame(frame);
      window.clearTimeout(timer);
      observer.disconnect();
      document.removeEventListener('focusin', onFocusIn, true);
      document.removeEventListener('pointerdown', stop, true);
      document.removeEventListener('keydown', stop, true);
    };
    const onFocusIn = (event: FocusEvent) => {
      if (!returnPending || document.querySelector(OVERLAYS)) return;
      const main = document.getElementById('main-content');
      if (!main || main.contains(event.target as Node)) return;
      returnPending = false;
      // Still waiting for our frame: it will move focus on from the trigger.
      if (!timer) return;
      main.focus({ preventScroll: true });
      stop();
    };
    const settle = () => {
      if (document.querySelector(OVERLAYS)) returnPending = true;
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        // Radix keeps closing overlays mounted during their exit animation.
        // Moving focus sooner would fight their focus trap / return-to-trigger.
        if (document.querySelector(OVERLAYS)) return;
        const main = document.getElementById('main-content');
        if (!main || main.closest('[aria-hidden="true"], [inert]')) return;
        // Respect a destination's own autofocus and any deliberate new input.
        if (document.activeElement === main || !main.contains(document.activeElement)) {
          main.focus({ preventScroll: true });
          main.scrollTo(0, 0);
        }
        if (!returnPending) {
          stop();
          return;
        }
        observer.disconnect();
        timer = window.setTimeout(stop, RETURN_FOCUS_MS);
      });
    };
    const observer = new MutationObserver(settle);
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['aria-hidden', 'inert'],
    });
    document.addEventListener('focusin', onFocusIn, true);
    document.addEventListener('pointerdown', stop, true);
    document.addEventListener('keydown', stop, true);
    settle();
    return stop;
  }, [pathname]);

  return null;
}
