import {
  defaultValueOf,
  type Figures,
  type FilterLike,
  type FilterValues,
} from '../filters/filters';

/** What the server answers about the numbers in the texts of a dashboard. */
export interface Told {
  figures: Figures;
  /** Why there is none, by the key of the question. */
  failed: Record<string, string>;
}

/** The questions with numbers in the texts read every filter: the server knows which ones each takes. */
export function figureParams(
  defs: FilterLike[],
  values: FilterValues,
  locale: string,
): Record<string, string> {
  const filters = Object.fromEntries(
    defs.flatMap((def) =>
      Object.hasOwn(values, def.key) || def.default !== undefined
        ? [[def.key, values[def.key] ?? defaultValueOf(def)]]
        : [],
    ),
  );
  return {
    locale,
    ...(Object.keys(filters).length > 0 ? { filters: JSON.stringify(filters) } : {}),
  };
}

/** Keeps only the answer to the last question, as the ones before it are of other filters. */
export function lastOnly<T>(): (asked: Promise<T>, take: (answer: T) => void) => Promise<void> {
  let turn = 0;
  return async (asked, take) => {
    turn += 1;
    const mine = turn;
    const answer = await asked;
    if (mine === turn) take(answer);
  };
}
