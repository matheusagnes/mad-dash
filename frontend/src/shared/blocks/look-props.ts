import type { CSSProperties } from 'react';
import type { Look } from './types';

/** The most of the color that goes behind a text. With more, a palette could hide it. */
export const MOST_COLOR = 33;

/** The class and the variables of an element that shows a look. */
export function lookProps(look: Look | null | undefined): { cls: string; style?: CSSProperties } {
  if (!look) return { cls: '' };
  const style: Record<string, string> = {};
  let cls = '';
  if (look.tone || look.strength !== undefined) {
    cls = ` look look-${look.tone ?? 'size'}`;
    if (look.strength !== undefined) style['--look-mix'] = `${look.strength * MOST_COLOR}%`;
  }
  if (look.bar) {
    cls += ` look-bar look-${look.tone ?? 'size'}`;
    style['--look-from'] = String(look.bar[0]);
    style['--look-long'] = String(look.bar[1] - look.bar[0]);
  }
  return { cls, style: style as CSSProperties };
}
