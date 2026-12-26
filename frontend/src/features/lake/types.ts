/** What the server says of the lake. The shapes are in backend/handlers/lakes and models/lake.go. */

export type Personal =
  'document' | 'card' | 'email' | 'phone' | 'address' | 'birth' | 'health' | 'secret';

/** What to do with a column. The server writes '' for one that is copied as it is. */
export type Treatment = 'keep' | 'leave_out' | 'mask' | 'code';

export interface LakeColumn {
  name: string;
  native: string;
  type: string;
  personal: Personal | '';
  treatment: Exclude<Treatment, 'keep'> | '';
  /** The name at the origin, when it is not `name` any more. */
  from?: string;
  /** It is not at the origin any more, and somebody chose to keep it. */
  gone?: boolean;
}

/** A column that is not at the origin as it was when the columns were chosen. */
export interface LakeChange {
  kind: 'new' | 'gone' | 'type';
  /** In the lake, unless it is new. */
  name: string;
  native: string;
  /** Empty for what cannot be copied. */
  type: string;
  was: string;
  /** The new column that one that is gone may be, with another name. */
  like: string;
  personal: Personal | '';
  /** It tells the rows apart, or says what changed. */
  needed: boolean;
}

export type Decision = 'copy' | 'leave_out' | 'keep' | 'remove' | 'join' | 'accept';

export interface LakeState {
  /** In this installation. */
  enabled: boolean;
  working: boolean;
  bytes: number | null;
  maxBytes: number;
  shortestMinutes: number;
  dataSourceUlid: string | null;
  /** For administrators, in megabytes: where a large question writes what does not fit in memory. */
  temporary: { limit: number; free: number; enough: boolean } | null;
  folder: boolean | null;
}

export type Note = 'free_text' | 'rounded';

/** What can be copied of a table of a database. */
export interface Offer {
  table: string;
  rows: number | null;
  columns: LakeColumn[];
  left: string[];
  key: string[];
  /** Where the database enforces no key: the columns that one can be made of. */
  keyChoices: string[];
  /** In bytes, where the database charges for what is read: a whole copy, and the most of one. */
  charge: { bytes: number; most: number } | null;
  marks: string[];
  notes: Record<string, Note[]>;
}

export type Check = {
  id?: string;
  kind: 'unique' | 'filled' | 'rows' | 'drop';
  columns: string[];
  limit: number;
  holds: boolean;
};

export interface Rhythm {
  kind: 'interval' | 'daily' | 'weekly' | 'monthly';
  hour?: number;
  minutes?: number;
  weekday?: number | null;
  monthday?: number | null;
  timezone?: string;
}

export interface Pace {
  rowsPerSecond: number;
  /** Of one copy, where the database charges for them. 0 is the limit of the connection. */
  maxBytes: number;
  hours: { from: number; to: number; timezone: string } | null;
}

export type Mode = 'whole' | 'changed';

export type RunStatus =
  | 'waiting'
  | 'reading'
  | 'publishing'
  | 'published'
  | 'held'
  | 'discarded'
  | 'failed'
  | 'cancelled';

/** Days of a column, both included. */
export interface Period {
  column: string;
  from: string;
  to: string;
}

export interface LakeRun {
  ulid: string;
  kind: Mode | 'keys' | 'account' | 'left' | 'period' | 'back';
  status: RunStatus;
  scheduled: boolean;
  rowsRead: number;
  /** Bytes, about, where the database charges for them. */
  charged: number;
  receipt: {
    rows: number;
    arrived: number;
    removed: number;
    missing: number;
    checks: { id: string; ok: boolean; found: number }[] | null;
  } | null;
  error: string | null;
  readyAt: string | null;
  startedAt: string | null;
  finishedAt: string | null;
  createdAt: string | null;
  /** The table can go back to how this one left it. */
  back: boolean;
  /** The moments that were read again, for `period`. The last one is not included. */
  period: Period | null;
  /** When the version of `back` was made. */
  from: string | null;
}

export type LakeTableState = 'ok' | 'empty' | 'running' | 'held' | 'failed' | 'late' | 'kept';

export interface LakeTable {
  ulid: string;
  dataSourceUlid: string;
  sourceTable: string;
  name: string;
  label: string;
  columns: LakeColumn[];
  key: string[];
  mode: Mode;
  changedColumn: string | null;
  checks: Check[];
  schedule: Rhythm | null;
  nextAt: string | null;
  rows: number | null;
  bytes: number | null;
  publishedAt: string | null;
  lastRun: LakeRun | null;
  state: LakeTableState;
  changes: LakeChange[];
  /** When the version that somebody went back to was made. The schedule waits. */
  keptFrom: string | null;
  createdAt: string | null;
  updatedAt: string | null;
}

/** Everything that is decided about the copy of a table. */
export type Choice = Pick<
  LakeTable,
  'label' | 'columns' | 'key' | 'mode' | 'changedColumn' | 'checks' | 'schedule'
>;

/** What a program wants to be copied. It only happens when a person approves this same seal. */
export interface LakePlan {
  ulid: string;
  status: 'waiting' | 'approved' | 'refused' | 'expired';
  dataSourceUlid: string;
  dataSourceName: string;
  sourceTable: string;
  /** A table that is there already. */
  changes: boolean;
  tableUlid: string | null;
  choice: Choice;
  before: Choice | null;
  rows: number | null;
  seal: string;
  proposedBy: string | null;
  decidedBy: string | null;
  decidedAt: string | null;
  expiresAt: string | null;
  createdAt: string | null;
}

/** Where a person was found. `sure` is a column that says who somebody is. */
export interface Place {
  tableUlid: string;
  table: string;
  column: string;
  rows: number;
  sure: boolean;
}

export interface Trace {
  places: Place[];
  mentions: { table: string; column: string; rows: number }[];
}

export interface Erasure {
  ulid: string;
  status: 'erasing' | 'done' | 'failed';
  error: string | null;
  by: string | null;
  columns: { table: string; column: string; rows: number }[];
  createdAt: string | null;
  finishedAt: string | null;
}

/** How somebody wants a table to be copied. */
export interface Wish {
  label: string;
  columns: { name: string; treatment: Treatment; personal: Personal | null }[];
  mode: Mode;
  changedColumn: string | null;
  /** null is the one that the table has. */
  key: string[] | null;
  checks: Check[];
  schedule: Rhythm | null;
}
