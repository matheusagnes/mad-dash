/**
 * React glue for the responsive resolver: measures the element a dashboard
 * grid is drawn into and resolves the document against that width.
 *
 * The measured element — not `window.innerWidth` — is what matters: in the
 * studio the canvas is what is left after the sidebar and the assistant dock,
 * and the editor's viewport-preview toggle narrows that same container to
 * simulate a phone. The iframe and the public page happen to measure ~the
 * viewport, which is exactly what they want.
 *
 * No dependencies beyond React (this file feeds the embed bundle too).
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  breakpointForWidth,
  columnsForBreakpoint,
  resolveLayoutDoc,
  type LayoutBreakpoint,
  type LayoutGeometry,
  type LayoutSourceLike,
  type LayoutTabLike,
  type ResolvedLayout,
} from './responsive';

/** Width assumed before the first measurement (SSR-free, but jsdom-safe). */
const FALLBACK_WIDTH = 1024;

function viewportWidth(): number {
  return typeof window === 'undefined' ? FALLBACK_WIDTH : window.innerWidth || FALLBACK_WIDTH;
}

/**
 * Observes an element's content width.
 *
 * The initial value is the viewport width rather than 0: a dashboard grid
 * fills its channel, so guessing the viewport gets the FIRST paint on the
 * right breakpoint instead of flashing a desktop grid on a phone. A measured
 * width of 0 (a detached node, jsdom) also falls back to it.
 */
export function useElementWidth<E extends HTMLElement>(): {
  ref: React.RefObject<E | null>;
  width: number;
} {
  const ref = useRef<E | null>(null);
  const [width, setWidth] = useState(viewportWidth);

  useEffect(() => {
    const element = ref.current;
    const measure = () => {
      const measured = element?.getBoundingClientRect().width ?? 0;
      setWidth(measured > 0 ? measured : viewportWidth());
    };

    measure();

    // ResizeObserver catches the cases a window listener cannot: the studio's
    // sidebar collapsing, the assistant dock opening, the editor's viewport
    // preview clamping the canvas.
    if (element && typeof ResizeObserver !== 'undefined') {
      const observer = new ResizeObserver(measure);
      observer.observe(element);
      return () => observer.disconnect();
    }

    if (typeof window === 'undefined') return;
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, []);

  return { ref, width };
}

/**
 * Measure + resolve in one call: attach `ref` to the grid container and read
 * `layout` for the resolved positions of every tab.
 */
export function useResponsiveLayout<
  I extends LayoutGeometry,
  T extends LayoutTabLike,
  E extends HTMLElement = HTMLDivElement,
>(
  source: LayoutSourceLike<I, T>,
  options: { width?: number } = {},
): {
  ref: React.RefObject<E | null>;
  width: number;
  breakpoint: LayoutBreakpoint;
  columns: number;
  layout: ResolvedLayout<I, T>;
} {
  const { ref, width: measured } = useElementWidth<E>();
  // An explicit width (the editor's device preview) wins over the measurement.
  const width = options.width ?? measured;
  const layout = useMemo(() => resolveLayoutDoc<I, T>(source, width), [source, width]);

  return {
    ref,
    width,
    breakpoint: layout.breakpoint,
    columns: layout.columns,
    layout,
  };
}

export { breakpointForWidth, columnsForBreakpoint };
