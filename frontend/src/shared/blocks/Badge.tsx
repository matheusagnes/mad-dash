import type { BadgeItem } from './types';

export function Badge({ b }: { b: BadgeItem }) {
  return <span className={'badge ' + (b.tone ?? 'neutral')}>{b.label}</span>;
}
