/**
 * Columns whose type does not tell what their values are (mirror of backend/engine/model/reading.go):
 * a date in a text, seconds since 1970 in a number, or many values in one JSON document.
 */
import { humanizeLabel, identifierFrom, uniqueIdentifier } from './definition';
import type { ColumnField, FieldType, Reading } from '../types';

export interface ReadAs {
  type: FieldType;
  /** Nothing for a text that is only a text. */
  read: Reading | '';
}

/** The type of a field over a column, and how its values are read when that type is another one. */
export function typeAndReading(
  native: FieldType,
  readAs: ReadAs | null | undefined,
): Pick<ColumnField, 'type' | 'read'> {
  if (!readAs) return { type: native };
  return { type: readAs.type, ...(readAs.read && { read: readAs.read }) };
}

const ofText: Reading[] = ['dmy', 'mdy', 'iso', 'ymd', 'epoch', 'epoch_ms'];

/** What the values of a column can be read as, by the type that the database gives it. */
export function readingsOf(native: FieldType): ReadAs[] {
  const moments = (reads: Reading[]) =>
    (['date', 'datetime'] as const).flatMap((type) => reads.map((read) => ({ type, read })));
  if (native === 'number')
    return [...moments(['epoch', 'epoch_ms']), { type: 'date', read: 'ymd' }];
  if (native !== 'string') return [];
  return [
    ...moments(ofText),
    { type: 'number', read: 'decimal_point' },
    { type: 'number', read: 'decimal_comma' },
  ];
}

const KEY = /^[\p{L}\p{N}_$@: -]{1,64}$/u;
const DEEPEST = 6;
const MOST = 100;

export function isPath(path: string): boolean {
  const keys = path.split('.');
  return keys.length <= DEEPEST && keys.every((key) => KEY.test(key));
}

export interface DocumentField {
  path: string;
  type: FieldType;
}

const DAY = /^\d{4}-\d\d-\d\d$/;
const MOMENT = /^\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?Z?$/;

function typeOf(value: unknown): FieldType {
  if (typeof value === 'number') return 'number';
  if (typeof value === 'boolean') return 'boolean';
  if (typeof value === 'string' && DAY.test(value)) return 'date';
  if (typeof value === 'string' && MOMENT.test(value)) return 'datetime';
  return 'string';
}

function parsed(value: unknown): unknown {
  if (typeof value !== 'string') return value;
  try {
    return JSON.parse(value);
  } catch {
    return null;
  }
}

/** The single values that are inside of some documents, in the order in which they are found. */
export function documentFields(documents: readonly unknown[]): DocumentField[] {
  const found = new Map<string, FieldType | null>();
  const visit = (value: unknown, keys: string[]) => {
    if (value !== null && typeof value === 'object') {
      if (Array.isArray(value) || keys.length === DEEPEST) return;
      for (const [key, inner] of Object.entries(value)) {
        if (KEY.test(key)) visit(inner, [...keys, key]);
      }
      return;
    }
    if (keys.length === 0) return;
    const path = keys.join('.');
    if (found.size === MOST && !found.has(path)) return;
    const before = found.get(path) ?? null;
    if (value === null) {
      found.set(path, before);
      return;
    }
    const type = typeOf(value);
    found.set(path, before === null || before === type ? type : 'string');
  };
  for (const document of documents) visit(parsed(document), []);
  return [...found].map(([path, type]) => ({ path, type: type ?? 'string' }));
}

/** Fields for some paths of the document in a column. */
export function fieldsInside(
  of: Pick<ColumnField, 'table' | 'column'>,
  chosen: readonly DocumentField[],
  takenNames: readonly string[],
): ColumnField[] {
  const taken = [...takenNames];
  return chosen.map(({ path, type }) => {
    const base = identifierFrom(`${of.column}_${path}`).slice(0, 60);
    const name = uniqueIdentifier(base, taken);
    taken.push(name);
    const label = humanizeLabel(path.split('.').at(-1) ?? path);
    return { name, label, type, table: of.table, column: of.column, path };
  });
}

/** The values that gave nothing, of rows with what is written and what was read. */
export function notRead(rows: readonly (readonly unknown[])[]): { values: string[]; of: number } {
  const written = rows
    .map(([value, read]) => ({ value: String(value ?? '').trim(), read }))
    .filter(({ value }) => value !== '');
  return {
    values: written.filter(({ read }) => read === null).map(({ value }) => value.slice(0, 40)),
    of: written.length,
  };
}
