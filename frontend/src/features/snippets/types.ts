/** An org-shared, reusable SQL fragment. `sql` is plain text — no templating. */
export interface SqlSnippet {
  ulid: string;
  name: string;
  description: string | null;
  sql: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface SqlSnippetPayload {
  name: string;
  description?: string | null;
  sql: string;
}
