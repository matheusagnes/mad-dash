/**
 * What a question ends with, when it has steps after the first one or columns of its own
 * (mirror of `answered` in backend/engine/widget).
 *
 * The widget editor changes the first question only. The rest is kept as it is in `written`,
 * and is edited in Explore.
 */
import type { ModelQuery, ModelStep, PivotQuery } from '../types';

/** What a query has that the widget editor does not edit. */
export type WrittenQuery = Pick<ModelQuery, 'source' | 'joins' | 'columns' | 'measures' | 'steps'>;
export type WrittenPivot = Pick<PivotQuery, 'from' | 'source' | 'joins' | 'columns' | 'measures'>;

export interface Ending {
  groups: string[];
  numbers: string[];
  calculations: string[];
}

/** A step that groups nothing and has no metrics keeps every column of the one before. */
export const passesOn = (step: ModelStep): boolean =>
  (step.dimensions ?? []).length + (step.metrics ?? []).length === 0;

export function endingOf(query: Partial<ModelQuery>): Ending {
  const own = (step: ModelStep): Ending => ({
    groups: (step.dimensions ?? []).map((dimension) => dimension.field),
    numbers: [...(step.metrics ?? [])],
    calculations: (step.calculations ?? []).map((calculation) => calculation.name),
  });
  return (query.steps ?? []).reduce<Ending>((before, step) => {
    if (!passesOn(step)) return own(step);
    const columns = step.columns ?? [];
    const named = (number: boolean) =>
      columns.filter((column) => (column.type === 'number') === number).map(({ name }) => name);
    return {
      groups: [...before.groups, ...named(false)],
      numbers: [...before.numbers, ...named(true)],
      calculations: [],
    };
  }, own(query));
}

/** Only the parts that are there, or undefined when there is none. */
function present<T extends object>(parts: T): T | undefined {
  const filled = Object.entries(parts).filter(
    ([, value]) => value !== undefined && !(Array.isArray(value) && value.length === 0),
  );
  return filled.length > 0 ? (Object.fromEntries(filled) as T) : undefined;
}

export const writtenOf = ({ source, joins, columns, measures, steps }: Partial<ModelQuery>) =>
  present<WrittenQuery>({ source, joins, columns, measures, steps });

export const writtenInPivot = ({ from, source, joins, columns, measures }: Partial<PivotQuery>) =>
  present<WrittenPivot>({ from, source, joins, columns, measures });

/** Whether it is about a saved question. Then it has no model. */
export const asksQuestion = (written: WrittenQuery | WrittenPivot | undefined): boolean =>
  written !== undefined &&
  (written.source !== undefined || ('from' in written && written.from?.source !== undefined));
