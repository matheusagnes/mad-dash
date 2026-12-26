import type { DisplayStyle } from '../types';

/** engine/widget: how many other cards may lend a number to a goal, a band or a rule. */
export const MOST_LENDERS = 5;

export function canBorrow({ goals = [], zones = [], conditions = [] }: DisplayStyle): boolean {
  const cards = [...goals, ...zones, ...conditions].flatMap(({ card }) => card ?? []);
  return new Set(cards).size < MOST_LENDERS;
}
