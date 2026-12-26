/**
 * Frontend mirror of GET /api/v1/search.
 *
 * The envelope always carries all five groups — an empty group is an empty
 * list, never a missing key — so the palette can render stable sections.
 */

export const SEARCH_GROUPS = [
  'dashboards',
  'widgets',
  'datasets',
  'datasources',
  'collections',
] as const;

export type SearchGroup = (typeof SEARCH_GROUPS)[number];

export interface SearchHit {
  ulid: string;
  name: string;
  description: string | null;
  /** Per-group metadata bag (kind, engine, dataset name, …). */
  extra: Record<string, unknown>;
  /** Only when it was asked with filters. */
  updatedAt?: string;
}

export interface SearchFilters {
  q: string;
  /** The term is in the SQL, and not in the name. For who edits. */
  in: '' | 'sql';
  type: SearchGroup | '';
  author: string;
  from: string;
  to: string;
  verified: boolean;
}

export type SearchResults = Record<SearchGroup, SearchHit[]>;

/** Shortest term the backend accepts (validated there too). */
export const SEARCH_MIN_LENGTH = 2;

/** The values of one field of a model that have the term. */
export interface FoundRecords {
  dataset: { ulid: string; name: string };
  field: string;
  label: string;
  values: unknown[];
}
