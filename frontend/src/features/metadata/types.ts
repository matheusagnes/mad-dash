/**
 * Frontend mirror of /api/v1/metadata.
 *
 * Table metadata is ADVISORY PRESENTATION. Everything here decides what a
 * human READS — a label instead of `cust_id_fk`, a currency instead of a bare
 * number, a customer name instead of an id. None of it changes what a saved
 * widget queries or returns, which is why an admin can curate a raw schema
 * without auditing every dashboard first.
 *
 * A connection is addressed by ulid and a table by `?table=` — never a path
 * segment, because table names legitimately contain characters a path segment
 * does not survive.
 */

import type { ReadAs } from '@/features/datasets/lib/readings';

/**
 * The presentation intent of a column, on top of its storage type. Same
 * vocabulary as a dataset field (engine/model) — there is
 * deliberately only ONE in the product.
 */
export const SEMANTIC_TYPES = [
  'currency',
  'percent',
  'quantity',
  'country',
  'url',
  'email',
  'identifier',
] as const;
export type SemanticType = (typeof SEMANTIC_TYPES)[number];

/** Semantic types that only pair with a `number` column. */
export const NUMERIC_SEMANTIC_TYPES: readonly SemanticType[] = ['currency', 'percent', 'quantity'];

/** What the rows of a table are. */
export const TABLE_KINDS = [
  'person',
  'product',
  'transaction',
  'event',
  'place',
  'reference',
] as const;
export type TableKind = (typeof TABLE_KINDS)[number];

/** ISO 4217 subset the formatter offers. */
export const CURRENCIES = ['BRL', 'USD', 'EUR'] as const;
export type Currency = (typeof CURRENCIES)[number];

export function isNumericSemanticType(value: SemanticType): boolean {
  return NUMERIC_SEMANTIC_TYPES.includes(value);
}

export interface FormatOptions {
  currency?: Currency;
  decimals?: number;
  compact?: boolean;
}

/** Storage type inferred from the engine's native column type. */
export type ColumnStorageType = 'string' | 'number' | 'date' | 'datetime' | 'boolean';

/** "Show `customers.name` wherever this column appears." */
export interface ForeignKeyTarget {
  table: string;
  /** Target column this one matches on (the target's key). */
  keyColumn: string | null;
  /** Target column to DISPLAY; null falls back to the target's label column. */
  labelColumn: string | null;
}

/** One table's overrides, as they appear in the whole-connection map. */
export interface TableMetadataEntry {
  displayName: string | null;
  description: string | null;
  hidden: boolean;
  /** Shown when this table is the target of an FK remap. */
  labelColumn: string | null;
  orphanedAt: string | null;
}

/** One column's overrides, as they appear in the whole-connection map. */
export interface ColumnMetadataEntry {
  displayName: string | null;
  description: string | null;
  hidden: boolean;
  semanticType: SemanticType | null;
  formatOptions: FormatOptions | null;
  fkTable: string | null;
  fkKeyColumn: string | null;
  fkLabelColumn: string | null;
  orphanedAt: string | null;
}

/**
 * The whole connection in ONE response: two dictionaries keyed by physical
 * name, which is exactly how every screen looks metadata up.
 */
export interface MetadataMap {
  dataSource: { ulid: string; name: string; engine: string };
  tables: Record<string, TableMetadataEntry | undefined>;
  columns: Record<string, Record<string, ColumnMetadataEntry | undefined> | undefined>;
}

export interface MetadataMapMeta {
  orphanedTables: number;
  orphanedColumns: number;
  fingerprint: string;
}

/** Admin table list row: the physical table merged with its overrides. */
export interface MetadataTableRow {
  name: string;
  type: 'table' | 'view';
  columnsCount: number;
  rowEstimate: number | null;
  displayName: string | null;
  description: string | null;
  hidden: boolean;
  labelColumn: string | null;
  customizedColumns: number;
  hiddenColumns: number;
}

/** Admin column editor row: physical facts + the override currently stored. */
export interface MetadataColumnRow {
  name: string;
  nativeType: string;
  type: ColumnStorageType;
  isPrimary: boolean;
  isForeign: boolean;
  /** Semantic types that pair with `type` — the server's own answer. */
  semanticTypeOptions: SemanticType[];
  displayName: string | null;
  description: string | null;
  hidden: boolean;
  semanticType: SemanticType | null;
  formatOptions: FormatOptions | null;
  /** Another type for the values, when the one of the column does not tell what they are. */
  readAs?: ReadAs | null;
  /** What the values were found to be, which `readAs` changes. */
  found?: ReadAs;
  fk: ForeignKeyTarget | null;
}

export interface MetadataColumnsPayload {
  table: {
    name: string;
    type: 'table' | 'view';
    columnsCount: number;
    rowEstimate: number | null;
    displayName: string | null;
    description: string | null;
    hidden: boolean;
    labelColumn: string | null;
    internal: boolean;
    library: boolean;
    kind: TableKind | null;
    owner: { ulid: string; name: string } | null;
  };
  columns: MetadataColumnRow[];
}

/** Rows whose table or column stopped being reported by introspection. */
export interface MetadataOrphans {
  tables: Array<{ table: string; displayName: string | null; orphanedAt: string | null }>;
  columns: Array<{
    table: string;
    column: string;
    displayName: string | null;
    orphanedAt: string | null;
  }>;
}

/**
 * One column patch. Omitted keys are LEFT ALONE; an explicit `null` clears the
 * override ("restaurar padrão" for that one field).
 */
export interface ColumnPatch {
  column: string;
  displayName?: string | null;
  description?: string | null;
  hidden?: boolean;
  semanticType?: SemanticType | null;
  formatOptions?: FormatOptions | null;
  readAs?: ReadAs | null;
  fk?: { table: string; keyColumn: string; labelColumn?: string | null } | null;
}

export interface TablePatch {
  displayName?: string | null;
  description?: string | null;
  hidden?: boolean;
  labelColumn?: string | null;
  internal?: boolean;
  library?: boolean;
  kind?: TableKind | null;
  ownerUlid?: string | null;
}

export interface MetadataUpdate {
  table: string;
  attributes?: TablePatch;
  /** A bulk action is simply many patches in ONE request and one transaction. */
  columns?: ColumnPatch[];
}

/** Visibility filter of the admin table list. */
export type HiddenFilter = 'all' | 'visible' | 'hidden';

export interface MetadataPageMeta {
  page: number;
  perPage: number;
  total: number;
}
