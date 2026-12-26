import type { CSSProperties, ReactNode } from 'react';
import type { Look } from './types';
import { Icon } from './Icon';
import { blockTexts } from './texts';

/** The most of the color that goes behind a text. With more, a palette could hide it. */
export const MOST_COLOR = 33;

const ICONS = { pos: 'check', warn: 'alert', neg: 'cross', neutral: 'dot' } as const;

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

/** A color never comes alone: a rule has a sign, and the words of what it means. */
export function Looked({ look, children }: { look?: Look | null; children: ReactNode }) {
  if (!look?.tone || look.strength !== undefined) return <>{children}</>;
  const meaning = look.label ?? blockTexts().tones[look.tone];
  return (
    <span className="look-text" title={meaning}>
      <span className="look-sign">
        <Icon name={ICONS[look.tone]} size={10} />
      </span>
      {children}
      <span className="look-hidden"> ({meaning})</span>
    </span>
  );
}

/** The same for a number with room for the words. */
export function LookChip({ look }: { look?: Look }) {
  if (!look?.tone) return null;
  return (
    <span className={`look-chip look-${look.tone}`}>
      <Icon name={ICONS[look.tone]} size={10} /> {look.label ?? blockTexts().tones[look.tone]}
    </span>
  );
}
