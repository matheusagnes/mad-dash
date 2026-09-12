import { useEffect, useRef } from 'react';
import { useLocation } from 'react-router';

/** Continue reading in the new page, after any navigation overlay has closed. */
export function RouteFocus() {
  const { pathname } = useLocation();
  const previousPath = useRef(pathname);

  useEffect(() => {
    if (previousPath.current === pathname) return;
    previousPath.current = pathname;
    let frame = 0;
    let finished = false;
    const stop = () => {
      finished = true;
      cancelAnimationFrame(frame);
      observer.disconnect();
      document.removeEventListener('pointerdown', stop, true);
      document.removeEventListener('keydown', stop, true);
    };
    const settle = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        if (finished) return;
        // Radix keeps closing overlays mounted during their exit animation.
        // Moving focus sooner would fight their focus trap / return-to-trigger.
        if (document.querySelector('[role="dialog"], [role="alertdialog"], [role="menu"]')) return;
        const main = document.getElementById('main-content');
        if (!main || main.closest('[aria-hidden="true"], [inert]')) return;
        // Respect a destination's own autofocus and any deliberate new input.
        if (document.activeElement === main || !main.contains(document.activeElement)) {
          main.focus({ preventScroll: true });
          main.scrollTo(0, 0);
        }
        stop();
      });
    };
    const observer = new MutationObserver(settle);
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['aria-hidden', 'inert'],
    });
    document.addEventListener('pointerdown', stop, true);
    document.addEventListener('keydown', stop, true);
    settle();
    return stop;
  }, [pathname]);

  return null;
}
