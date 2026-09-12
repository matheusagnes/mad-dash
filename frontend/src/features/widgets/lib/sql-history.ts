/**
 * Query history — the last SQL runs, per TAB SESSION.
 *
 * Deliberately local (sessionStorage, `md.sqlHistory`) rather than server-side:
 * a draft query is scratch work, it can name columns that no longer exist and
 * it is nobody else's business. Snippets are the sharing mechanism; this is
 * the undo rope for "what did I just run?".
 *
 * Rules: newest first, capped at 30, deduped by a hash of the SQL — re-running
 * the same statement MOVES its entry to the front with the fresh timestamp and
 * row count instead of adding a second row.
 *
 * Every sessionStorage access is guarded: the API throws in private-mode Safari
 * and when the quota is full, is absent outside the browser, and history is
 * never important enough to break a query run over.
 */

/** null when there is no usable store (non-browser, blocked by policy). */
function storage(): Storage | null {
  try {
    return typeof globalThis.sessionStorage === 'undefined' ? null : globalThis.sessionStorage;
  } catch {
    return null;
  }
}

export const SQL_HISTORY_KEY = 'md.sqlHistory';
export const SQL_HISTORY_CAP = 30;

export interface SqlHistoryEntry {
  /** FNV-1a of the trimmed SQL — the dedupe key, stable across sessions. */
  hash: string;
  sql: string;
  /** Which connector it ran against; null when the run predates one. */
  datasourceUlid: string | null;
  /** ISO instant of the run. */
  ranAt: string;
  rowCount: number;
}

/** FNV-1a (32-bit) over the trimmed statement, hex-encoded. */
export function hashSql(sql: string): string {
  const text = sql.trim();
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i += 1) {
    hash ^= text.charCodeAt(i);
    // >>> 0 keeps the running value an unsigned 32-bit int.
    hash = (hash + ((hash << 1) + (hash << 4) + (hash << 7) + (hash << 8) + (hash << 24))) >>> 0;
  }
  return hash.toString(16).padStart(8, '0');
}

function isEntry(value: unknown): value is SqlHistoryEntry {
  if (value === null || typeof value !== 'object') return false;
  const entry = value as Record<string, unknown>;
  return (
    typeof entry.hash === 'string' &&
    typeof entry.sql === 'string' &&
    typeof entry.ranAt === 'string' &&
    typeof entry.rowCount === 'number' &&
    (entry.datasourceUlid === null || typeof entry.datasourceUlid === 'string')
  );
}

/** Newest first. A corrupt or hand-edited value reads as an empty history. */
export function readSqlHistory(): SqlHistoryEntry[] {
  try {
    const raw = storage()?.getItem(SQL_HISTORY_KEY) ?? null;
    if (raw === null) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(isEntry).slice(0, SQL_HISTORY_CAP);
  } catch {
    return [];
  }
}

/**
 * Records one successful run and returns the new history.
 *
 * Blank SQL is ignored (there is nothing to restore), and the returned list is
 * what the caller should render — reading back is not guaranteed to work if
 * the write was rejected.
 */
export function pushSqlHistory(entry: {
  sql: string;
  datasourceUlid: string | null;
  rowCount: number;
  /** Injectable for tests; defaults to now. */
  ranAt?: string;
}): SqlHistoryEntry[] {
  if (entry.sql.trim() === '') return readSqlHistory();

  const hash = hashSql(entry.sql);
  const next: SqlHistoryEntry[] = [
    {
      hash,
      sql: entry.sql,
      datasourceUlid: entry.datasourceUlid,
      ranAt: entry.ranAt ?? new Date().toISOString(),
      rowCount: entry.rowCount,
    },
    ...readSqlHistory().filter((existing) => existing.hash !== hash),
  ].slice(0, SQL_HISTORY_CAP);

  try {
    storage()?.setItem(SQL_HISTORY_KEY, JSON.stringify(next));
  } catch {
    // Quota or a disabled store — the in-memory list is still correct.
  }

  return next;
}

export function clearSqlHistory(): void {
  try {
    storage()?.removeItem(SQL_HISTORY_KEY);
  } catch {
    // Nothing to do: the caller renders the empty list either way.
  }
}
