import { describe, expect, it } from 'vitest';
import { formatSql } from './sql-format';

const flat = (sql: string) => sql.replace(/\s+/g, ' ').trim();

describe('formatSql', () => {
  it.each(['pgsql', 'mysql', 'sqlsrv', 'sqlite', 'duckdb', 'clickhouse', 'bigquery', null])(
    'only moves the text of a query for %s',
    async (engine) => {
      const sql = 'select a, sum(b) from t where :when [[and region in (:places)]] group by a';
      const laidOut = await formatSql(sql, engine);
      expect(laidOut.split('\n').length).toBeGreaterThan(3);
      expect(laidOut).toContain(':when');
      expect(
        flat(laidOut)
          .replace(/\[\[ ?/g, '[[')
          .replace(/ ?\]\]/g, ']]')
          .replace(/\( | \)/g, (at) => at.trim()),
      ).toBe(sql);
    },
  );

  it('leaves the texts of the query alone', async () => {
    expect(await formatSql("select '[[a]] :b' as x", 'pgsql')).toContain("'[[a]] :b'");
  });

  it('fails with what it does not read, and the editor keeps the text', async () => {
    await expect(formatSql("select 'open", 'pgsql')).rejects.toThrow();
  });
});
