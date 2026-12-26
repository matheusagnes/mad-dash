/**
 * Pure helpers over the dataset definition: identifier generation, semantic
 * type guessing, auto-populated column fields and FK join suggestions.
 * No store/react imports — everything here is unit-testable in node.
 */
import type { SchemaTable } from '@/features/datasources/types';
import { FIELD_TYPES, isCalculatedField } from '../types';
import type {
  ColumnField,
  DatasetDefinition,
  DatasetField,
  DatasetJoin,
  FieldType,
  JoinCardinality,
} from '../types';

import { typeAndReading, type ReadAs } from './readings';

export const IDENTIFIER_RE = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Raw client-DB column type → semantic field type (best effort). */
export function guessFieldType(rawType: string): FieldType {
  const type = rawType.toLowerCase();
  if (/bool/.test(type)) return 'boolean';
  if (/int|serial|decimal|numeric|float|double|real|money/.test(type)) return 'number';
  if (/timestamp|datetime/.test(type)) return 'datetime';
  if (/date/.test(type)) return 'date';
  return 'string';
}

/** Sanitizes any raw name into a valid identifier ('' never returned). */
export function identifierFrom(raw: string): string {
  const cleaned = raw.replace(/[^A-Za-z0-9_]/g, '_').replace(/^[0-9]+/, '');
  return cleaned === '' ? 't' : cleaned;
}

/** `base`, or `base_2`, `base_3`… until it is free among `taken`. */
export function uniqueIdentifier(base: string, taken: readonly string[]): string {
  if (!taken.includes(base)) return base;
  let n = 2;
  while (taken.includes(`${base}_${n}`)) n += 1;
  return `${base}_${n}`;
}

/** "order_date" → "Order date" (default label for auto-included columns). */
export function humanizeLabel(name: string): string {
  const spaced = name.replace(/_+/g, ' ').trim();
  return spaced === '' ? name : spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

/**
 * Column fields for a newly added table (every column included by default).
 * Name policy: plain column name; on collision `${alias}_${column}`; then a
 * numeric suffix.
 */
export function fieldsForTable(
  alias: string,
  columns: ReadonlyArray<{ name: string; type: string; label?: string; readAs?: ReadAs }>,
  takenNames: readonly string[],
): ColumnField[] {
  const taken = [...takenNames];
  return columns.map((column) => {
    const base = identifierFrom(column.name);
    const name = taken.includes(base)
      ? uniqueIdentifier(identifierFrom(`${alias}_${column.name}`), taken)
      : base;
    taken.push(name);
    return {
      name,
      // A curated display name from the table metadata wins over the
      // humanized physical name — the modelling step starts correct.
      label: column.label ?? humanizeLabel(column.name),
      ...typeAndReading(guessFieldType(column.type), column.readAs),
      table: alias,
      column: column.name,
    };
  });
}

/**
 * Probe column type → semantic field type. The probe returns the backend's
 * normalized portable types (which include FieldType 1:1) but tolerates raw
 * driver types too, falling back to the same guess used for schema columns.
 */
export function fieldTypeFromColumnType(raw: string): FieldType {
  return (FIELD_TYPES as readonly string[]).includes(raw)
    ? (raw as FieldType)
    : guessFieldType(raw);
}

/**
 * "Detectar campos" merge: keeps existing column fields matched by their
 * source `column` (labels/types untouched), appends fields for new columns,
 * and does NOT drop fields whose column vanished — the Fields tab flags those
 * (with a remove action) instead of silently losing user edits.
 * SQL-mode drafts store column fields with the `table: ''` sentinel (see
 * model-store); it is stripped when the wire definition is projected.
 */
export function mergeSqlFields(
  fields: DatasetField[],
  columns: ReadonlyArray<{ name: string; type: string }>,
): DatasetField[] {
  const known = new Set(
    fields.filter((field): field is ColumnField => !isCalculatedField(field)).map((f) => f.column),
  );
  const taken = fields.map((field) => field.name);
  const added: ColumnField[] = [];
  for (const column of columns) {
    if (known.has(column.name)) continue;
    const name = uniqueIdentifier(identifierFrom(column.name), taken);
    taken.push(name);
    added.push({
      name,
      label: humanizeLabel(column.name),
      type: fieldTypeFromColumnType(column.type),
      table: '',
      column: column.name,
    });
  }
  return added.length > 0 ? [...fields, ...added] : fields;
}

export interface JoinSuggestion {
  leftAlias: string;
  leftColumn: string;
  rightAlias: string;
  rightColumn: string;
}

/**
 * FK auto-suggestions: for every chosen table whose schema column is a
 * foreign key referencing another chosen table, offer a one-click join —
 * unless an equivalent join (either direction) already exists.
 */
export function joinSuggestions(
  definition: Pick<DatasetDefinition, 'tables' | 'joins'>,
  schemaTables: readonly SchemaTable[],
): JoinSuggestion[] {
  const byName = new Map(schemaTables.map((table) => [table.name, table]));
  const covered = (a: string, aCol: string, b: string, bCol: string) =>
    definition.joins.some(
      (join) =>
        (join.left === a &&
          join.right === b &&
          join.on.some((c) => c.left === aCol && c.right === bCol)) ||
        (join.left === b &&
          join.right === a &&
          join.on.some((c) => c.left === bCol && c.right === aCol)),
    );

  const suggestions: JoinSuggestion[] = [];
  for (const table of definition.tables) {
    const schema = byName.get(table.name);
    if (!schema) continue;
    for (const column of schema.columns) {
      if (!column.isForeign || !column.references) continue;
      for (const target of definition.tables) {
        if (target.alias === table.alias || target.name !== column.references.table) continue;
        if (covered(table.alias, column.name, target.alias, column.references.column)) continue;
        suggestions.push({
          leftAlias: table.alias,
          leftColumn: column.name,
          rightAlias: target.alias,
          rightColumn: column.references.column,
        });
      }
    }
  }
  return suggestions;
}

/** Aliases not reachable from `primary` through the declared joins. */
export function unreachableAliases(
  definition: Pick<DatasetDefinition, 'primary' | 'tables' | 'joins'>,
): string[] {
  const aliases = definition.tables.map((table) => table.alias);
  if (!aliases.includes(definition.primary)) return aliases;
  const reached = new Set([definition.primary]);
  let grew = true;
  while (grew) {
    grew = false;
    for (const join of definition.joins) {
      if (reached.has(join.left) && !reached.has(join.right) && aliases.includes(join.right)) {
        reached.add(join.right);
        grew = true;
      }
      if (reached.has(join.right) && !reached.has(join.left) && aliases.includes(join.left)) {
        reached.add(join.left);
        grew = true;
      }
    }
  }
  return aliases.filter((alias) => !reached.has(alias));
}

// ── fan-out metadata (cardinality + keys) ──────────────────────────────────

/** The table's primary-key columns, in schema order ([] when it has none). */
export function primaryKeyOf(table: SchemaTable | undefined): string[] {
  return (table?.columns ?? []).filter((column) => column.isPrimary).map((column) => column.name);
}

/**
 * Every column set the database guarantees unique for a table: its primary
 * key plus every UNIQUE index.
 */
function uniqueColumnSets(table: SchemaTable | undefined): string[][] {
  const sets: string[][] = [];
  const pk = primaryKeyOf(table);
  if (pk.length > 0) sets.push(pk);
  for (const index of table?.indexes ?? []) {
    if (index.unique && index.columns.length > 0) sets.push(index.columns);
  }
  return sets;
}

/**
 * Introspected cardinality SUGGESTION for a join: when the columns it matches
 * on the RIGHT side cover a primary key or a unique index, at most one right
 * row can match each left row ('one'); otherwise assume the safe 'many'.
 * A suggestion is never stored on its own — the user confirms it.
 */
export function suggestCardinality(
  join: Pick<DatasetJoin, 'right' | 'on'>,
  tables: ReadonlyArray<{ alias: string; name: string }>,
  schemaTables: readonly SchemaTable[] | undefined,
): JoinCardinality {
  const name = tables.find((table) => table.alias === join.right)?.name;
  const schema = schemaTables?.find((table) => table.name === name);
  if (!schema) return 'many';

  const matched = new Set(
    join.on.map((condition) => condition.right).filter((column) => column !== ''),
  );
  if (matched.size === 0) return 'many';

  const covered = uniqueColumnSets(schema).some((columns) =>
    columns.every((column) => matched.has(column)),
  );
  return covered ? 'one' : 'many';
}

/** Introspected key SUGGESTION for a table: its primary key, when known. */
export function suggestTableKey(
  tableName: string,
  schemaTables: readonly SchemaTable[] | undefined,
): string[] {
  return primaryKeyOf(schemaTables?.find((table) => table.name === tableName));
}

/**
 * Aliases that a to-many join repeats and that carry no key — exactly the
 * ones the server refuses to aggregate (semantic.fanout_key_missing).
 *
 * Mirrors engine/sqlgen: the graph is a tree rooted at `primary`, an edge is
 * only trusted in its declared direction, and an alias is multiplied by every
 * to-many edge whose child is not on its own path from the root.
 */
export function fanoutRisks(
  definition: Pick<DatasetDefinition, 'primary' | 'tables' | 'joins'>,
): string[] {
  const aliases = definition.tables.map((table) => table.alias);
  if (!aliases.includes(definition.primary)) return [];

  // BFS from primary: parent chain + the edge that discovered each alias.
  const parentOf = new Map<string, string>();
  const manyChildren: string[] = [];
  const seen = new Set([definition.primary]);
  const queue = [definition.primary];
  while (queue.length > 0) {
    const current = queue.shift() as string;
    for (const join of definition.joins) {
      if (join.left !== current && join.right !== current) continue;
      const next = join.left === current ? join.right : join.left;
      if (seen.has(next) || !aliases.includes(next)) continue;
      seen.add(next);
      parentOf.set(next, current);
      queue.push(next);
      // Only the declared direction is trusted (backwards = unknown = many).
      if (!(join.right === next && join.cardinality === 'one')) manyChildren.push(next);
    }
  }
  if (manyChildren.length === 0) return [];

  const keyed = new Set(
    definition.tables.filter((table) => (table.key ?? []).length > 0).map((table) => table.alias),
  );
  return [...seen].filter((alias) => {
    if (keyed.has(alias)) return false;
    const path = new Set<string>([alias]);
    let walk = alias;
    while (parentOf.has(walk)) {
      walk = parentOf.get(walk) as string;
      path.add(walk);
    }
    return manyChildren.some((child) => !path.has(child));
  });
}
