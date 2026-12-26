// Contract for POST /api/v1/uploads/csv — one CSV becomes one table in the
// organization's managed SQLite database, plus the "Uploads" data source that
// points at it (created on the first upload, reused afterwards).
import type { DataSource } from '@/features/datasources/types';

/** Logical column type the SERVER inferred — the client preview never decides. */
export type UploadColumnType = 'integer' | 'real' | 'date' | 'text';

export interface UploadColumn {
  /** Slugified SQL identifier the table actually uses. */
  name: string;
  /** The header as it appeared in the file, so a user recognizes it. */
  label: string;
  type: UploadColumnType;
}

export interface CsvUploadResult {
  dataSource: DataSource;
  table: string;
  columns: UploadColumn[];
  rowCount: number;
}

export type UploadMode = 'create' | 'replace' | 'append';

export interface CsvUploadPayload {
  file: File;
  table: string;
  mode: UploadMode;
  sheet?: string;
  types?: UploadColumnType[];
  reviewToken?: string;
}

export interface SpreadsheetPreview {
  sheets: string[];
  sheet: string | null;
  columns: UploadColumn[];
  rows: (string | null)[][];
  rowCount: number;
  formulaCount: number;
  reviewToken: string;
  canImport: boolean;
  /** The columns that keep the rows from being added to the table. */
  missingColumns?: string[];
  extraColumns?: string[];
  /** This file went to this table before. */
  repeated?: boolean;
  existing: { rowCount: number; columns: { name: string; type: string }[] } | null;
}

/** A table that somebody sent and that is still there, with what reads it. */
export interface SentTable {
  name: string;
  rowCount: number;
  lastImport: UploadHistoryItem;
  usedBy: {
    items: { id: string; type: 'dataset' | 'widget' | 'table'; name: string; href: string }[];
    /** What the person may not know of. */
    hidden: number;
  };
}

export interface UploadHistoryItem {
  ulid: string;
  table: string;
  fileName: string;
  sheet: string | null;
  mode: UploadMode;
  rowCount: number;
  columns: UploadColumn[];
  createdAt: string;
}
