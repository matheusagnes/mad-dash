/** Ready pieces of a dashboard. The author only chooses the card of each place. */
import type { AnyLayoutItem } from '../types';
import { newItemId } from './layout';

type Place = Pick<AnyLayoutItem, 'x' | 'y' | 'w' | 'h'>;

const row = (y: number, h: number, ...widths: number[]): Place[] =>
  widths.map((w, i) => ({ x: widths.slice(0, i).reduce((sum, one) => sum + one, 0), y, w, h }));

export const SECTIONS = {
  numbers: row(0, 2, 3, 3, 3, 3),
  summary: [...row(0, 2, 4, 4, 4), ...row(2, 5, 12)],
  detail: [...row(0, 5, 8, 4), ...row(5, 5, 12)],
  compare: row(0, 5, 6, 6),
  grid: [...row(0, 4, 4, 4, 4), ...row(4, 4, 4, 4, 4)],
} satisfies Record<string, Place[]>;

export type Section = keyof typeof SECTIONS;

/** The items of a section, under its title. A place without a card stays out. */
export function sectionItems(
  section: Section,
  title: string,
  cards: (string | undefined)[],
): AnyLayoutItem[] {
  const heading: AnyLayoutItem[] = title.trim()
    ? [
        {
          kind: 'text',
          id: newItemId('txt'),
          variant: 'heading',
          text: title.trim(),
          ...row(0, 1, 12)[0]!,
        },
      ]
    : [];
  return [
    ...heading,
    ...SECTIONS[section].flatMap((place, i): AnyLayoutItem[] =>
      cards[i] ? [{ widget: cards[i], ...place, y: place.y + heading.length }] : [],
    ),
  ];
}
