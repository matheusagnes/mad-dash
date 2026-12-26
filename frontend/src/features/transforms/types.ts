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

export interface Wish {
  label: string;
  description: string | null;
  sql?: string;
  datasetUlid?: string;
  question?: object;
  mode: Mode;
  changedColumn: string | null;
  overlap: number;
  key: string[];
  tags: string[];
  checks: Check[];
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
  content: { sql: string | null; mode: Mode; tags: string[] };
}

/** What the explorer sends to /transforms/new, in the state of the navigation. */
export interface AskedQuestion {
  datasetUlid: string;
  spec: object;
}

export interface Limits {
  rows: number;
  seconds: number;
}
