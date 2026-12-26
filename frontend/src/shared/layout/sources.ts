/** The widgets that a dashboard draws: one or more in a card, and the numbers over a picture. */
import { combine, figureOf } from '../blocks/recast';
import type { Block, Kpi } from '../blocks/types';

export interface Source<B = unknown> {
  widget: string;
  /** What each filter does to it, by the key of the filter. */
  bindings?: Record<string, B>;
}

export interface Spot<B = unknown> extends Source<B> {
  /** Of its middle, from 0 to 100. */
  x: number;
  y: number;
  size?: 'small' | 'large';
  tone?: 'dark' | 'accent';
  label?: string;
}

/** Values of the filters that go together. */
export interface Scenario {
  id: string;
  name: string;
  values: Record<string, string>;
}

type Placed<B> = (Source<B> & { with?: Source<B>[] }) | { kind: 'text'; spots?: Spot<B>[] };

export function sourcesIn<B>(items: Array<Placed<B>>): Array<Source<B>> {
  return items.flatMap((item) =>
    'widget' in item
      ? [{ widget: item.widget, bindings: item.bindings }, ...(item.with ?? [])]
      : (item.spots ?? []),
  );
}

export interface Answer {
  status?: string;
  block?: Block;
  name?: string;
  meta?: object;
}

/** What the server says of a card that a point of a chart of many questions no longer has. */
const ABOUT_ONE = ['drill', 'points', 'table'];

/**
 * The answers of the widgets of a card as one. The card is the first of them: when that one
 * fails, so does the card. The others that fail, or that do not go with it, are named under it.
 */
export function together<A extends Answer>(first: A | undefined, others: Answer[]): A | undefined {
  if (!first?.block || first.status === 'error' || others.length === 0) return first;
  const drawn = others.filter((one) => one.block && one.status !== 'error');
  const failed = others.filter((one) => one.status === 'error');
  const named = (one: Answer) => ({ name: one.name ?? '', block: one.block! });
  const { block, left } = combine(named(first), drawn.map(named));
  const out = [...left, ...failed.map((one) => one.name ?? '')];
  const notices = 'notices' in block ? block.notices : undefined;
  const meta = Object.fromEntries(
    Object.entries(first.meta ?? {}).filter(([key]) => !ABOUT_ONE.includes(key)),
  );
  return {
    ...first,
    meta,
    block:
      out.length === 0
        ? block
        : ({
            ...block,
            notices: [
              ...(notices ?? []),
              { reason: 'not_together', count: out.length, examples: out.filter(Boolean) },
            ],
          } as Block),
  };
}

/** The number of a spot, or null when its widget has none or did not answer. */
export const spotOf = (answer: Answer | undefined): Kpi | null =>
  answer?.block && answer.status !== 'error'
    ? figureOf({ name: answer.name ?? '', block: answer.block })
    : null;
