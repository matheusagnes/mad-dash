/**
 * The ref of an element that scrolls when it does not fit in its card. Only then it stops the
 * keyboard, which some browsers do not do by themselves.
 */
export function focusIfScrolls(element: HTMLElement | null): (() => void) | undefined {
  if (!element || typeof ResizeObserver === 'undefined') return;
  const update = () => {
    if (element.scrollHeight > element.clientHeight + 1) element.tabIndex = 0;
    else element.removeAttribute('tabindex');
  };
  const observer = new ResizeObserver(update);
  observer.observe(element);
  // What is inside may grow while the card stays as it is.
  for (const child of element.children) observer.observe(child);
  return () => observer.disconnect();
}
