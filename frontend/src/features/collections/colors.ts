/**
 * Collection color tokens → studio theme colors.
 *
 * The backend only ever stores the token NAME; the mapping lives here so a
 * theme change re-tints every collection at once and dark mode follows the
 * token layer automatically (see styles/tokens.css). Six of the eight reuse
 * the categorical chart palette, which is exactly the set already tuned for
 * both modes.
 */
import type { CollectionColor } from './types';

export const COLLECTION_COLOR_VARS: Record<CollectionColor, string> = {
  blue: 'var(--c-1)',
  teal: 'var(--c-2)',
  amber: 'var(--c-3)',
  violet: 'var(--c-4)',
  pink: 'var(--c-5)',
  green: 'var(--c-6)',
  red: 'var(--neg)',
  slate: 'var(--muted)',
};

/** CSS color for a (possibly absent or unknown) token — neutral by default. */
export function collectionColorVar(color: CollectionColor | null | undefined): string {
  return (color && COLLECTION_COLOR_VARS[color]) || 'var(--muted)';
}
