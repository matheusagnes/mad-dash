/** What the server says of the generated tables. The shapes are in backend/models/transform.go. */

import type { Check, Rhythm } from '@/features/lake/types';

export type Mode = 'whole' | 'changed';

export interface TransformRun {
  ulid: string;
  kind: Mode;
  status: 'waiting' | 'reading' | 'publishing' | 'published' | 'failed' | 'cancelled';
  /** Nobody asked for it. */
  scheduled: boolean;
  rowsRead: number;
  rows: number | null;
  checks: (Check & { ok: boolean; found: number })[];
  error: string | null;
  /** What the database said, for who may read it. */
  driverMessage: string | null;
  /** What the code printed, and its error. It may have rows of the tables. */
  output: string | null;
  startedAt: string | null;
  finishedAt: string | null;
  createdAt: string | null;
}

export interface Named {
  ulid: string;
  label: string;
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
  from: Named[];
  tags: string[];
  /** What has to be true of the new rows. */
  checks: Check[];
  /** Somebody decided to show the table to more people than the ones who see its origins. */
  opening: { by: string | null; at: string | null; whole: boolean } | null;
  /** It has rows of a connection with rules for them, which are not followed here. */
  ruled: boolean;
  /** The model that can read this table in place of what it reads now. */
  converts: Named | null;
  rows: number | null;
  publishedAt: string | null;
  lastRun: TransformRun | null;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface InspectedTable {
  name: string;
  label: string;
  rows: number | null;
  columns: number;
  publishedAt: string | null;
  /** It changed after the generated table was made of it. */
  newer: boolean;
}

export interface Filled {
  rows: number;
  emptyPercent: number;
  distinct: number;
  min: string | null;
  max: string | null;
}

export interface InspectedColumn extends Filled {
  name: string;
  type: string;
  common: Array<{ value: string; rows: number }>;
  spread: Array<{ from: number | string; to: number | string; rows: number }>;
  origin: {
    table: string;
    column: string;
    sampledRows: number | null;
    filled: Filled | null;
  } | null;
}

export interface JoinedSide {
  rows: number;
  empty: number;
  matched: number;
  many: number;
  most: number;
}

export interface InspectedJoin {
  kind: 'inner' | 'left' | 'right' | 'full';
  left: string;
  right: string;
  on: Array<{ left: string; right: string }>;
  /** Why there are no numbers. */
  unknown: string | null;
  found: { left: JoinedSide; right: JoinedSide; after: number; oneIn: number } | null;
}

export interface Inspection {
  table: InspectedTable;
  /** `changed`: the rows are still of another query. `unread`: nobody can read it any more. */
  query: 'read' | 'changed' | 'unread';
  from: InspectedTable[];
  sampledRows: number | null;
  columns: InspectedColumn[];
  moreColumns: number;
  hiddenColumns: number;
  problem: string | null;
  joins: InspectedJoin[];
  otherJoins: number;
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
  tags: string[];
  checks: Check[];
}

/** How many rows go in and out of a block. */
export interface BlockCounts {
  in: { block: string; rows: number }[];
  out: number;
  /** How many keys of a join are more than once on its second side. */
  repeated: number | null;
}

/** What a plan says of a table. */
export interface PlannedTable {
  name: string;
  label: string;
  description: string | null;
  /** Without it the table is made of a question over a model, which a plan does not change. */
  sql: string | null;
  datasetUlid: string | null;
  mode: Mode;
  changedColumn: string | null;
  overlap: number;
  key: string[];
  tags: string[];
  checks: Check[];
}

/** A table that a program asked for, and that waits for a person. */
export interface TransformPlan {
  ulid: string;
  status: 'waiting' | 'approved' | 'refused' | 'expired';
  changes: boolean;
  transformUlid: string | null;
  wish: PlannedTable;
  before: PlannedTable | null;
  columns: string[];
  /** Of what the person reads: the server approves that, or says that it is another. */
  seal: string;
  proposedBy: string | null;
  decidedBy: string | null;
  decidedAt: string | null;
  expiresAt: string | null;
  createdAt: string | null;
}

/** When the tables with some labels are made, or all of them when there are none. */
export interface Schedule {
  ulid: string;
  name: string;
  tags: string[];
  schedule: Rhythm | null;
  nextAt: string | null;
  tables: Named[];
  last: { at: string | null; made: number; failed: number; open: number } | null;
}

export type ScheduleWish = Pick<Schedule, 'name' | 'tags' | 'schedule'>;

export interface Version {
  version: number;
  label: string;
  description: string | null;
  changes: { changed?: string[] }[];
  restoredFrom: number | null;
  createdBy: { ulid: string; name: string } | null;
  createdAt: string | null;
  content: { sql: string | null; code: string | null; mode: Mode; tags: string[] };
}

/** What the explorer sends to /transforms/new, in the state of the navigation. */
export interface AskedQuestion {
  datasetUlid: string;
  spec: object;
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
