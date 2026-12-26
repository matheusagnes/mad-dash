import type { ReactNode } from 'react';
import type { Look } from './types';
import { Icon } from './Icon';
import { blockTexts } from './texts';

const ICONS = { pos: 'check', warn: 'alert', neg: 'cross', neutral: 'dot' } as const;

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
