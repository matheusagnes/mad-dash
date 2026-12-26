/** What the server says of the generated tables. The shapes are in backend/models/transform.go. */

export type Mode = 'whole' | 'changed';

export interface TransformRun {
  ulid: string;
  kind: Mode;
  status: 'waiting' | 'reading' | 'publishing' | 'published' | 'failed' | 'cancelled';
  /** Nobody asked for it. */
  scheduled: boolean;
  rowsRead: number;
  rows: number | null;
  error: string | null;
  /** What the database said, for who may read it. */
  driverMessage: string | null;
  /** What the code printed, and its error. It may have rows of the tables. */
  output: string | null;
  inspection: Inspection | null;
  startedAt: string | null;
  finishedAt: string | null;
  createdAt: string | null;
}

export interface Transform {
  ulid: string;
  dataSourceUlid: string;
  name: string;
  label: string;
  description: string | null;
  sql: string | null;
  /** The Python that makes the table of the ones in reads. */
  code: string | null;
  datasetUlid: string | null;
  question: Record<string, unknown> | null;
  mode: Mode;
  changedColumn: string | null;
  /** How much is read again before the last change: hours, or a number. */
  overlap: number;
  key: string[];
  reads: string[];
  from: { ulid: string; label: string }[];
  rows: number | null;
  publishedAt: string | null;
  lastRun: TransformRun | null;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface Wish {
  label: string;
  description: string | null;
  sql?: string;
  code?: string;
  reads?: string[];
  datasetUlid?: string;
  question?: object;
  mode: Mode;
  changedColumn: string | null;
  overlap: number;
  key: string[];
}

/** What the explorer sends to /transforms/new, in the state of the navigation. */
export interface AskedQuestion {
  datasetUlid: string;
  spec: object;
}

/** What went into a table and what came out of it, in one run. */
export interface Inspection {
  read: { name: string; rows: number | null }[] | null;
  made: { name: string; type: string; empty: number }[] | null;
}

export interface Python {
  /** The installation has where to run it. */
  installed: boolean;
  /** An administrator turned it on. */
  enabled: boolean;
}

export interface Limits {
  rows: number;
  seconds: number;
  python: Python;
}

/** What a code did with the first rows of its tables. */
export interface Trial {
  columns: { name: string; type: string }[];
  rows: (string | number | boolean | null)[][];
  count: number;
  ms: number;
  said: string;
  failure: { code: string; message: string; line: number } | null;
}
