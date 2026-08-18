/**
 * Schema-aware SQL autocomplete for the Monaco editor (pure helpers — no
 * React/Monaco imports, so they stay testable). Ported from the reference
 * database-manager sql-complete and adapted to the mad-dash schema payload.
 *
 * Sources: schema (tables/views/columns) + SQL keywords. Light context:
 * `FROM`/`JOIN` → tables; `alias.` → columns of THAT alias; general case →
 * keywords + tables + columns scoped to the FROM tables of the current
 * subquery. Ranking/filtering of the typed text is Monaco's job — here we
 * only select the right candidate set.
 */
import type { DataSourceSchemaPayload } from '@/features/datasources/types';

export type SqlSuggestionKind = 'table' | 'view' | 'column' | 'keyword';

export interface RawSuggestion {
  label: string;
  kind: SqlSuggestionKind;
  detail?: string;
  insertText: string;
}

/** Common keywords/functions — canonical uppercase (read-only studio: no DML). */
const SQL_KEYWORDS = [
  'SELECT', 'FROM', 'WHERE', 'INNER JOIN', 'LEFT JOIN', 'RIGHT JOIN', 'FULL JOIN', 'JOIN',
  'ON', 'AS', 'WITH', 'GROUP BY', 'ORDER BY', 'HAVING', 'LIMIT', 'OFFSET', 'DISTINCT',
  'UNION', 'UNION ALL', 'AND', 'OR', 'NOT', 'IN', 'IS NULL', 'IS NOT NULL', 'LIKE',
  'ILIKE', 'BETWEEN', 'EXISTS', 'CASE', 'WHEN', 'THEN', 'ELSE', 'END', 'ASC', 'DESC',
  'COUNT', 'SUM', 'AVG', 'MIN', 'MAX', 'COALESCE', 'NULLIF', 'CAST', 'NOW', 'CURRENT_DATE',
];

/** Keywords that typically precede a TABLE NAME. */
const TABLE_CTX_RE = /\b(from|join)\s+["'`]?[\w$]*$/i;

export interface SqlCandidates {
  tables: RawSuggestion[];
  columns: RawSuggestion[];
  /** lowercase table name → its columns (for `alias.` resolution). */
  byTable: Map<string, RawSuggestion[]>;
  keywords: RawSuggestion[];
}

/** Pre-computes candidates from the schema (memoizable per `schema`). */
export function buildCandidates(schema: DataSourceSchemaPayload | null): SqlCandidates {
  const tables: RawSuggestion[] = [];
  const byTable = new Map<string, RawSuggestion[]>();
  const colSeen = new Map<string, RawSuggestion>();

  for (const t of schema?.tables ?? []) {
    tables.push({
      label: t.name,
      kind: t.type === 'view' ? 'view' : 'table',
      detail: t.type === 'view' ? 'view' : `table · ${t.columns.length} col`,
      insertText: t.name,
    });
    const cols: RawSuggestion[] = t.columns.map((c) => ({
      label: c.name,
      kind: 'column' as const,
      detail: c.isPrimary ? `${c.type} · PK` : c.type,
      insertText: c.name,
    }));
    byTable.set(t.name.toLowerCase(), cols);
    for (const c of cols) {
      if (!colSeen.has(c.label.toLowerCase())) colSeen.set(c.label.toLowerCase(), c);
    }
  }

  const keywords: RawSuggestion[] = SQL_KEYWORDS.map((k) => ({
    label: k,
    kind: 'keyword',
    detail: 'SQL',
    insertText: k,
  }));
  return { tables, columns: [...colSeen.values()], byTable, keywords };
}

/** Words that are NOT an alias when they follow a table name. */
const RESERVED_AFTER_TABLE = new Set([
  'on', 'where', 'inner', 'left', 'right', 'full', 'join', 'group', 'order', 'limit',
  'using', 'and', 'or', 'as',
]);

/** alias/name → real table map, scanning `FROM`/`JOIN … [AS] alias`. */
function aliasMap(sql: string): Map<string, string> {
  const map = new Map<string, string>();
  const re = /\b(?:from|join)\s+["'`]?([\w$]+)["'`]?(?:\s+(?:as\s+)?["'`]?([\w$]+)["'`]?)?/gi;
  let m: RegExpExecArray | null;
  while ((m = re.exec(sql))) {
    const table = m[1];
    const alias = m[2];
    map.set(table.toLowerCase(), table);
    if (alias && !RESERVED_AFTER_TABLE.has(alias.toLowerCase())) {
      map.set(alias.toLowerCase(), table);
    }
  }
  return map;
}

/** Lowercase tables referenced by the current FROM/JOIN that exist in the schema. */
function fromTables(scopeSrc: string, cand: SqlCandidates): Set<string> {
  const out = new Set<string>();
  for (const t of aliasMap(scopeSrc).values()) {
    const key = t.toLowerCase();
    if (cand.byTable.has(key)) out.add(key);
  }
  return out;
}

/**
 * The caret's subquery "spine": text-before-cursor with every ALREADY-CLOSED
 * `(...)` group removed. What remains is the current query + its ancestors
 * (still-open parens) — so sibling/closed subselects and function calls never
 * leak their tables into scope. Correlated subqueries keep the outer tables
 * (valid SQL). Best-effort: parens inside string literals can confuse (rare).
 */
function subqueryScope(before: string): string {
  let s = before;
  let prev: string;
  do {
    prev = s;
    s = s.replace(/\([^()]*\)/g, ' ');
  } while (s !== prev);
  return s;
}

/**
 * Suggestion set for the caret at offset `pos` (no ranking — Monaco filters
 * and sorts by the typed text). Returns `[]` when nothing is useful.
 */
export function getSchemaSuggestions(
  text: string,
  pos: number,
  cand: SqlCandidates,
): RawSuggestion[] {
  const before = text.slice(0, pos);
  const scopeSrc = subqueryScope(before);

  // `qualifier.` → columns of that alias/table. The qualifier may be a
  // FROM/JOIN alias (resolved on the current subquery spine) OR the table
  // name itself (e.g. `select users.` before any FROM) — resolve via aliasMap
  // and fall back to known table names. Only degrade to "all columns" when
  // the qualifier is genuinely unknown.
  const dot = /([A-Za-z_][\w$]*)\.[\w$]*$/.exec(before);
  if (dot) {
    const q = dot[1].toLowerCase();
    const table = aliasMap(scopeSrc).get(q) ?? (cand.byTable.has(q) ? q : undefined);
    const cols = table ? cand.byTable.get(table.toLowerCase()) : undefined;
    if (cols && cols.length) return cols;
    return cand.columns;
  }

  if (TABLE_CTX_RE.test(before)) return cand.tables;

  // General case (SELECT/WHERE/ON/CASE WHEN/…): scope to the FROM/JOIN tables
  // of the current subquery (+ correlated ancestors). No FROM yet → offer
  // everything (keywords + all tables/columns).
  const scope = fromTables(scopeSrc, cand);
  if (!scope.size) return [...cand.keywords, ...cand.tables, ...cand.columns];

  const seen = new Set<string>();
  const cols: RawSuggestion[] = [];
  for (const key of scope) {
    for (const c of cand.byTable.get(key) ?? []) {
      if (!seen.has(c.label.toLowerCase())) {
        seen.add(c.label.toLowerCase());
        cols.push(c);
      }
    }
  }
  const tables = cand.tables.filter((t) => scope.has(t.label.toLowerCase()));
  return [...cand.keywords, ...tables, ...cols];
}
