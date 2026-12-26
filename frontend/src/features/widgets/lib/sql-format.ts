import type { SqlLanguage } from 'sql-formatter';

const LANGUAGES: Record<string, SqlLanguage> = {
  pgsql: 'postgresql',
  mysql: 'mysql',
  sqlsrv: 'transactsql',
  sqlite: 'sqlite',
  duckdb: 'duckdb',
  clickhouse: 'clickhouse',
};

// `[[ … ]]` is a part that is only there when its parameters have a value. In SQL Server and in
// SQLite a bracket begins a name, so while the text is laid out something else is in its place.
const OPENS = '\uE000';
const CLOSES = '\uE001';

/** Lays the SQL out in lines. It fails with what the formatter does not understand. */
export async function formatSql(sql: string, engine: string | null): Promise<string> {
  const { format } = await import('sql-formatter');
  const laidOut = format(sql.replaceAll('[[', OPENS).replaceAll(']]', CLOSES), {
    language: LANGUAGES[engine ?? ''] ?? 'sql',
    keywordCase: 'preserve',
    paramTypes: { named: [':'], custom: [{ regex: `[${OPENS}${CLOSES}]` }] },
  });
  return laidOut.replaceAll(OPENS, '[[').replaceAll(CLOSES, ']]');
}
