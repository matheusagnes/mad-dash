/**
 * What the header of a column of the result offers: a part of it, or it next to another. Each
 * offer is a column of the question, with a formula that anybody can edit after.
 */
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { isTemporal } from '@/features/widgets/lib/model-fields';
import type { ColumnType, ResultColumn } from '@/features/widgets/types';
import type { FieldType } from '@/features/datasets/types';
import { isTogether } from './question-spec';
import {
  isCalculateStep,
  isGroupStep,
  isLimitStep,
  stagesOf,
  type ExploreQuestion,
  type ExploreStepInput,
} from '../types';
import { freeName } from './stages';

export type Part =
  'year' | 'quarter' | 'month' | 'weekday' | 'day' | 'hour' | 'domain' | 'site' | 'firstWord';

const DATE_PARTS: Part[] = ['year', 'quarter', 'month', 'weekday', 'day'];

/** A column of the result that a formula can read. */
export interface ReadColumn {
  /** The field that the question groups by, or passes on. */
  ref: string;
  /** Which of the groups by this field it is, from 1: it can be there by month and by year. */
  nth: number;
  label: string;
  type: ColumnType;
}

/** What a step after this one calls it, as the server does. */
export const nameAfter = ({ ref, nth }: ReadColumn): string => (nth === 1 ? ref : `${ref}_${nth}`);

/** The columns of a table by their keys there, without the numbers that were put together. */
export function readableColumns(
  columns: ResultColumn[],
  catalog: CatalogItem[],
): Map<string, ReadColumn> {
  const seen = new Map<string, number>();
  const readable = new Map<string, ReadColumn>();
  for (const { key, ref, label, type } of columns) {
    if (ref === undefined) continue;
    const nth = (seen.get(ref) ?? 0) + 1;
    seen.set(ref, nth);
    // The server names a column by its field, but for one that is there again.
    const name = nth === 1 ? ref : key;
    if (name && catalog.some((item) => item.kind === 'field' && item.name === ref))
      readable.set(name, { ref, nth, label: label ?? ref, type });
  }
  return readable;
}

/** What can be taken out of a column, as its type and the values on the screen tell. */
export function partsOf(column: ReadColumn, values: unknown[]): Part[] {
  if (isTemporal(column.type))
    return column.type === 'datetime' ? [...DATE_PARTS, 'hour'] : DATE_PARTS;
  const some = (pattern: RegExp) =>
    values.some((value) => typeof value === 'string' && pattern.test(value));
  if (column.type !== 'string') return [];
  if (some(/^[^\s@]+@[^\s@]+$/)) return ['domain'];
  if (some(/^[a-z]+:\/\//i)) return ['site'];
  return some(/\S\s+\S/) ? ['firstWord'] : [];
}

export const typeOfPart = (part: Part): FieldType =>
  part === 'domain' || part === 'site' || part === 'firstWord' ? 'string' : 'number';

export function partFormula(part: Part, name: string): string {
  if (part === 'domain') return `text_after(${name}, '@')`;
  if (part === 'site') return `text_before(text_after(${name}, '://'), '/')`;
  if (part === 'firstWord') return `text_before(${name}, ' ')`;
  return `extract(${part}, ${name})`;
}

/** Values of any type next to one another. An empty one leaves the other alone. */
export function joinedFormula(columns: ReadColumn[], names: string[]): string {
  const said = names.map((name, at) =>
    columns[at].type === 'string' ? `coalesce(${name}, '')` : `coalesce(cast(${name} as text), '')`,
  );
  return `trim(concat(${said.join(", ' ', ")}))`;
}

/** As many questions as the server takes in one chain (engine/sqlgen). */
const MAX_STAGES = 6;

/**
 * The steps that add a column to the result, or null when there is no way. In a question that
 * groups by the fields as they are, it is one more group, and changes none of the numbers.
 * After a range of a date, or a limit, it is about the answer.
 */
export function columnSteps(
  question: ExploreQuestion,
  reads: ReadColumn[],
  { label, type, write }: { label: string; type: FieldType; write: (names: string[]) => string },
  catalog: CatalogItem[],
): ExploreStepInput[] | null {
  const stages = stagesOf(question.steps);
  const stage = stages[stages.length - 1];
  const name = freeName(label, catalog);
  const adding = (names: string[]): ExploreStepInput => ({
    kind: 'column',
    column: { name, label, type, expression: write(names) },
  });
  const here = adding(reads.map(({ ref }) => ref));
  if (!isTogether(stage)) return [here];
  if (stage.some(isCalculateStep)) return null;
  const plain = reads.every(
    ({ ref, nth }) =>
      !stage.filter((step) => isGroupStep(step)).filter(({ field }) => field === ref)[nth - 1]
        ?.bucket,
  );
  if (plain && !stage.some(isLimitStep)) return [here, { kind: 'group', field: name }];
  return stages.length < MAX_STAGES ? [{ kind: 'next' }, adding(reads.map(nameAfter))] : null;
}
