import { type RefObject, useEffect, useEffectEvent, useLayoutEffect, useRef } from 'react';

type Ref<T extends HTMLElement> = RefObject<T | null>;

/** An element, or a place on the screen. */
type Anchor = RefObject<Pick<HTMLElement, 'getBoundingClientRect'> | null>;

/**
 * The ref of a panel that stays next to what opened it, in the top layer of the browser: a
 * dialog or a scrolling card around it would cut it otherwise.
 */
export function useAnchoredPopover(trigger: Anchor): Ref<HTMLDivElement> {
  const panel = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const element = panel.current;
    if (!element) return;
    element.showPopover?.();
    const place = () => {
      const at = trigger.current?.getBoundingClientRect();
      if (!at) return;
      const below = window.innerHeight - at.bottom - 12;
      const above = at.top - 12;
      const under = below >= Math.min(element.scrollHeight, above);
      element.style.maxHeight = `${Math.max(under ? below : above, 120)}px`;
      element.style.top = under ? `${at.bottom + 4}px` : 'auto';
      element.style.bottom = under ? 'auto' : `${window.innerHeight - at.top + 4}px`;
      const most = window.innerWidth - element.offsetWidth - 8;
      element.style.left = `${Math.max(8, Math.min(at.left, most))}px`;
    };
    place();
    element.querySelector('button')?.focus();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [trigger]);

  return panel;
}

/** Closes it with Escape, or when the person goes somewhere outside of root. */
export function useDismiss(
  open: boolean,
  root: Ref<HTMLElement>,
  trigger: Ref<HTMLElement>,
  close: () => void,
): void {
  const dismiss = useEffectEvent(close);
  useEffect(() => {
    if (!open) return;
    const outside = (event: Event) => {
      const to = event.target as Node;
      if (!root.current?.contains(to) && !trigger.current?.contains(to)) dismiss();
    };
    // On window, before a dialog around it hears the key and closes too.
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      // One inside this one closes first.
      const opened = root.current?.querySelectorAll('[aria-expanded="true"]') ?? [];
      if (Array.from(opened).some((one) => one !== trigger.current)) return;
      event.preventDefault();
      event.stopPropagation();
      dismiss();
      trigger.current?.focus();
    };
    window.addEventListener('pointerdown', outside, true);
    window.addEventListener('focusin', outside);
    window.addEventListener('keydown', escape, true);
    return () => {
      window.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('focusin', outside);
      window.removeEventListener('keydown', escape, true);
    };
  }, [open, root, trigger]);
}
