import type { SchemaTable } from '@/features/datasources/types';
import type {
  Check,
  LakeColumn,
  LakeTable,
  Mode,
  Offer,
  Personal,
  Rhythm,
  Treatment,
  Wish,
} from '../types';

/** A table on its way to the lake, as the person is choosing it. */
export interface Draft {
  label: string;
  columns: LakeColumn[];
  left: string[];
  key: string[];
  keyChoices: string[];
  charge: Offer['charge'];
  marks: string[];
  notes: Offer['notes'];
  mode: Mode;
  changedColumn: string;
  /** Besides the two that are always offered. */
  filled: string[];
  unique: boolean;
  drop: boolean;
  /** The ones that this screen does not offer, which somebody made another way. */
  others: Check[];
  /** What to do when a check fails: the version from before stays, or this one is shown anyway. */
  holds: boolean;
}

export const treatmentOf = (column: LakeColumn): Treatment => column.treatment || 'keep';

const DROP = 50;

/** What is good for most: what is personal stays out, and only what changed is copied when the
 * name of a column says when that was. */
export function draftOf(offer: Offer): Draft {
  const changed = offer.marks.find(saysWhenChanged);
  return {
    label: labelOf(offer.table),
    columns: offer.columns,
    left: offer.left,
    key: offer.key,
    keyChoices: offer.keyChoices,
    charge: offer.charge,
    marks: offer.marks,
    notes: offer.notes,
    mode: offer.key.length > 0 && changed ? 'changed' : 'whole',
    changedColumn: changed ?? offer.marks[0] ?? '',
    filled: [],
    unique: offer.key.length > 0,
    drop: true,
    others: [],
    holds: true,
  };
}

/** What the origin has, by the names that the columns have in the lake. */
function inLake(table: LakeTable, offer: Offer): Offer {
  const names = new Map(
    table.columns.flatMap(({ name, from }) => (from ? [[from, name] as const] : [])),
  );
  const joined = new Set(names.values());
  // Another column that got the old name since has no place in the lake.
  const free = (name: string) => names.has(name) || !joined.has(name);
  const named = (name: string) => names.get(name) ?? name;
  return {
    ...offer,
    columns: offer.columns
      .filter((column) => free(column.name))
      .map((column) => ({ ...column, name: named(column.name) })),
    key: offer.key.filter(free).map(named),
    keyChoices: offer.keyChoices.filter(free).map(named),
    marks: offer.marks.filter(free).map(named),
    notes: Object.fromEntries(
      Object.entries(offer.notes)
        .filter(([name]) => free(name))
        .map(([name, notes]) => [named(name), notes]),
    ),
  };
}

/** The choice of before, over what the table has today. A new column stays out until it is chosen,
 * and one that is not at the origin any more stays until somebody takes it out. */
export function draftFrom(table: LakeTable, at: Offer): Draft {
  const offer = inLake(table, at);
  const before = new Map(table.columns.map((column) => [column.name, column]));
  const there = new Set(offer.columns.map((column) => column.name));
  const gone = table.columns
    .filter((column) => column.treatment !== 'leave_out' && !there.has(column.name))
    .map((column) => ({ ...column, gone: true }));
  return {
    ...draftOf(offer),
    label: table.label,
    key: offer.keyChoices.length > 0 ? table.key : offer.key,
    columns: [
      ...offer.columns.map((column): LakeColumn => {
        const chosen = before.get(column.name);
        return chosen
          ? { ...column, personal: chosen.personal, treatment: chosen.treatment }
          : { ...column, treatment: 'leave_out' };
      }),
      ...gone,
    ],
    mode: table.mode,
    changedColumn: table.changedColumn ?? offer.marks[0] ?? '',
    filled: table.checks
      .filter((check) => check.kind === 'filled')
      .flatMap((check) => check.columns),
    unique: table.checks.some((check) => check.kind === 'unique'),
    drop: table.checks.some((check) => check.kind === 'drop'),
    others: table.checks.filter((check) => check.kind === 'rows'),
    holds: table.checks.every((check) => check.holds),
  };
}

/** pedidos_itens → Pedidos itens */
export function labelOf(table: string): string {
  const words = (table.split('.').at(-1) ?? table).replace(/[_-]+/g, ' ').trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export const saysWhenChanged = (column: string) =>
  /updat|atualiz|alter|modif|actualiz|chang/i.test(column);

const saysWhenCreated = (column: string) => /creat|criad|cread|insert|inclus|cadastr/i.test(column);

/** Without the whole key there is no telling two rows apart. */
export function keyOf(draft: Draft): string[] {
  const whole = draft.key.every((name) =>
    draft.columns.some((column) => {
      const treatment = treatmentOf(column);
      return column.name === name && (treatment === 'keep' || treatment === 'code');
    }),
  );
  return whole ? draft.key : [];
}

export const copiedOf = (draft: Draft) =>
  draft.columns.filter((column) => column.treatment !== 'leave_out');

/** The columns that can say what changed, and that arrive as they are. */
export function marksOf(draft: Draft): string[] {
  if (keyOf(draft).length === 0) return [];
  return draft.marks.filter((name) =>
    draft.columns.some((column) => column.name === name && treatmentOf(column) === 'keep'),
  );
}

/** The column that says what changed, or nothing when everything is copied. Another one never takes
 * the place of the one that was chosen: it would leave rows behind without a word. */
export function changedOf(draft: Draft): string | null {
  return draft.mode === 'changed' && marksOf(draft).includes(draft.changedColumn)
    ? draft.changedColumn
    : null;
}

/** Whether a column only knows of new rows, and not of the ones that change later. */
export const onlySaysNew = (draft: Draft, column: string) =>
  !saysWhenChanged(column) && (saysWhenCreated(column) || draft.key.includes(column));

/** What this person may do with a column. The server has the same rule, and the last word. */
export function treatmentsFor(personal: Personal | '', isAdmin: boolean): Treatment[] {
  if (personal === '') return ['keep', 'mask', 'code', 'leave_out'];
  const may: Treatment[] = ['leave_out'];
  if (personal !== 'health' && personal !== 'secret') may.push('mask');
  if (personal !== 'secret' || isAdmin) may.push('code');
  if (isAdmin) may.push('keep');
  return may;
}

export function wishOf(draft: Draft, schedule: Rhythm | null): Wish {
  const key = keyOf(draft);
  const changedColumn = changedOf(draft);
  const copied = new Set(copiedOf(draft).map((column) => column.name));
  const { holds } = draft;
  const checks: Check[] = draft.others.map((check) => ({ ...check, holds }));
  if (draft.unique && key.length > 0)
    checks.push({ kind: 'unique', columns: key, limit: 0, holds });
  if (draft.drop) checks.push({ kind: 'drop', columns: [], limit: DROP, holds });
  for (const name of draft.filled) {
    if (copied.has(name)) checks.push({ kind: 'filled', columns: [name], limit: 0, holds });
  }
  return {
    label: draft.label.trim(),
    columns: draft.columns.map((column) => ({
      name: column.name,
      treatment: treatmentOf(column),
      personal: column.personal || null,
    })),
    mode: changedColumn ? 'changed' : 'whole',
    changedColumn,
    key: draft.keyChoices.length > 0 ? key : null,
    checks,
    schedule,
  };
}

/** A table of six columns took from 21 to 28 bytes a row, compressed. */
const BYTES_OF_A_CELL = 4.5;

export function bytesOf(rows: number | null, columns: number): number | null {
  return rows === null ? null : Math.round(rows * columns * BYTES_OF_A_CELL);
}

export const LARGE = 20_000_000;

/** With a key and a date, and not huge: likely one of the business, and cheap to keep up to date. */
export function isSuggested(table: SchemaTable): boolean {
  return (
    (table.rowCount ?? 0) > 0 &&
    (table.rowCount ?? 0) < LARGE &&
    table.columns.some((column) => column.isPrimary) &&
    table.columns.some((column) => /date|time/i.test(column.type)) &&
    !/(^|[_.])(log|logs|audit|migrations|sessions|jobs|cache|tmp|temp|backup|bkp)([_.]|$)/i.test(
      table.name,
    )
  );
}

/** Whether the database finds the rows that changed without reading all of them. */
export function hasIndex(table: SchemaTable | undefined, column: string): boolean {
  return table?.indexes.some((index) => index.columns[0] === column) ?? false;
}
