import { type RefObject, useLayoutEffect, useState } from 'react';

/** With more than this part of the table standing still, a phone would have no room to scroll. */
const MOST = 0.6;
const NONE: number[] = [];

/**
 * Where each of the first columns stands while the others scroll under them. There are fewer
 * than asked when they do not fit. `of` changes with whatever may change their widths.
 */
export function useFrozen(
  region: RefObject<HTMLElement | null>,
  table: RefObject<HTMLTableElement | null>,
  count: number,
  of: string,
): number[] {
  const [lefts, setLefts] = useState<number[]>([]);
  useLayoutEffect(() => {
    const head = table.current?.tHead?.rows[0];
    if (!head || count === 0) return;
    const measure = () => {
      const next: number[] = [];
      let left = 0;
      for (const cell of Array.from(head.cells).slice(0, count)) {
        const right = left + cell.offsetWidth;
        if (next.length > 0 && right > (region.current?.clientWidth ?? 0) * MOST) break;
        next.push(left);
        left = right;
      }
      setLefts((now) => (now.join() === next.join() ? now : next));
    };
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(measure);
    if (region.current) watch.observe(region.current);
    for (const cell of Array.from(head.cells).slice(0, count)) watch.observe(cell);
    return () => watch.disconnect();
  }, [region, table, count, of]);

  return count === 0 ? NONE : lefts;
}
