export const SNIPPET_PARAM_KINDS = ['value', 'table', 'column'] as const;
export type SnippetParamKind = (typeof SNIPPET_PARAM_KINDS)[number];
export const SNIPPET_VALUE_TYPES = ['string', 'number', 'date'] as const;
export type SnippetValueType = (typeof SNIPPET_VALUE_TYPES)[number];

/** A `:name` of a snippet that whoever uses it fills in. */
export interface SnippetParam {
  name: string;
  /** A value stays a parameter of the query; a table and a column are written in it. */
  kind: SnippetParamKind;
  type?: SnippetValueType;
  label?: string;
}

/** An org-shared, reusable SQL fragment. */
export interface SqlSnippet {
  ulid: string;
  name: string;
  description: string | null;
  sql: string;
  params: SnippetParam[];
  /** The folder that says who sees and who changes it. Null is for the whole organization. */
  collection?: { ulid: string; name: string } | null;
  canEdit?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface SqlSnippetPayload {
  name: string;
  description?: string | null;
  collectionUlid?: string | null;
  /** Yes to more people seeing it in the other folder. */
  confirmAccess?: boolean;
  sql: string;
  params?: SnippetParam[];
}
