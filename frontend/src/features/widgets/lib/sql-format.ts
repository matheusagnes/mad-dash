import type { SqlLanguage } from 'sql-formatter';

const LANGUAGES: Record<string, SqlLanguage> = {
  pgsql: 'postgresql',
  mysql: 'mysql',
  sqlsrv: 'transactsql',
  sqlite: 'sqlite',
  duckdb: 'duckdb',
  clickhouse: 'clickhouse',
};

/** Lays the SQL out in lines. It fails with what the formatter does not understand. */
export async function formatSql(sql: string, engine: string | null): Promise<string> {
  const { format } = await import('sql-formatter');
  return format(sql, {
    language: LANGUAGES[engine ?? ''] ?? 'sql',
    keywordCase: 'preserve',
    // `:name` is a parameter, and `[[ … ]]` a part that is only there when it has a value.
    paramTypes: { named: [':'], custom: [{ regex: String.raw`\[\[|\]\]` }] },
  });
}
