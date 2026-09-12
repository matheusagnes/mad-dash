/**
 * Query history store: the cap, the dedupe-by-hash rule, and the tolerance
 * for a sessionStorage that is corrupt, hand-edited or simply unavailable.
 *
 * Runs in the `node` project (pure logic), which has no DOM — hence the
 * in-memory Storage stub. That is also the point of the module's own
 * `storage()` guard: nothing here may assume a browser.
 */
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
  SQL_HISTORY_CAP,
  SQL_HISTORY_KEY,
  clearSqlHistory,
  hashSql,
  pushSqlHistory,
  readSqlHistory,
} from './sql-history';

const DS = '01JZ0000000000000000000001';

/** Minimal in-memory Storage. `failWrites` simulates a full quota. */
function makeStorage(failWrites = false): Storage {
  const map = new Map<string, string>();
  return {
    get length() {
      return map.size;
    },
    key: (index: number) => [...map.keys()][index] ?? null,
    getItem: (key: string) => map.get(key) ?? null,
    setItem: (key: string, value: string) => {
      if (failWrites) throw new Error('QuotaExceededError');
      map.set(key, value);
    },
    removeItem: (key: string) => void map.delete(key),
    clear: () => map.clear(),
  } as Storage;
}

function push(sql: string, rowCount = 1, ranAt?: string) {
  return pushSqlHistory({ sql, datasourceUlid: DS, rowCount, ranAt });
}

beforeEach(() => {
  Object.defineProperty(globalThis, 'sessionStorage', {
    value: makeStorage(),
    configurable: true,
    writable: true,
  });
});

afterEach(() => {
  Reflect.deleteProperty(globalThis, 'sessionStorage');
});

describe('sql-history — recording runs', () => {
  it('starts empty and records the full entry', () => {
    expect(readSqlHistory()).toEqual([]);

    push('SELECT 1', 7, '2026-08-16T10:00:00.000Z');

    expect(readSqlHistory()).toEqual([
      {
        hash: hashSql('SELECT 1'),
        sql: 'SELECT 1',
        datasourceUlid: DS,
        ranAt: '2026-08-16T10:00:00.000Z',
        rowCount: 7,
      },
    ]);
  });

  it('keeps the newest run first', () => {
    push('SELECT 1');
    push('SELECT 2');
    push('SELECT 3');

    expect(readSqlHistory().map((entry) => entry.sql)).toEqual([
      'SELECT 3',
      'SELECT 2',
      'SELECT 1',
    ]);
  });

  it('ignores a blank statement', () => {
    push('   \n  ');
    expect(readSqlHistory()).toEqual([]);
  });

  it('records against a missing datasource as null', () => {
    pushSqlHistory({ sql: 'SELECT 1', datasourceUlid: null, rowCount: 0 });
    expect(readSqlHistory()[0].datasourceUlid).toBeNull();
  });
});

describe('sql-history — dedupe by sql hash', () => {
  it('moves a re-run to the front instead of duplicating it', () => {
    push('SELECT 1', 1, '2026-08-16T10:00:00.000Z');
    push('SELECT 2', 2, '2026-08-16T11:00:00.000Z');
    push('SELECT 1', 42, '2026-08-16T12:00:00.000Z');

    const history = readSqlHistory();
    expect(history).toHaveLength(2);
    expect(history[0].sql).toBe('SELECT 1');
    // …with the FRESH timestamp and row count.
    expect(history[0].ranAt).toBe('2026-08-16T12:00:00.000Z');
    expect(history[0].rowCount).toBe(42);
    expect(history[1].sql).toBe('SELECT 2');
  });

  it('treats statements differing only in surrounding whitespace as one', () => {
    expect(hashSql('  SELECT 1  ')).toBe(hashSql('SELECT 1'));

    push('SELECT 1');
    push('\n SELECT 1 \n');

    expect(readSqlHistory()).toHaveLength(1);
  });

  it('does not collide on genuinely different statements', () => {
    expect(hashSql('SELECT a FROM t')).not.toBe(hashSql('SELECT b FROM t'));
  });
});

describe('sql-history — the cap', () => {
  it(`keeps at most ${SQL_HISTORY_CAP} entries, dropping the oldest`, () => {
    for (let i = 0; i < SQL_HISTORY_CAP + 5; i += 1) push(`SELECT ${i}`);

    const history = readSqlHistory();
    expect(history).toHaveLength(SQL_HISTORY_CAP);
    expect(history[0].sql).toBe(`SELECT ${SQL_HISTORY_CAP + 4}`);
    expect(history.at(-1)?.sql).toBe('SELECT 5');
    expect(history.some((entry) => entry.sql === 'SELECT 0')).toBe(false);
  });

  it('returns the new history from push, without a re-read', () => {
    push('SELECT 1');
    const returned = push('SELECT 2');
    expect(returned.map((entry) => entry.sql)).toEqual(['SELECT 2', 'SELECT 1']);
  });
});

describe('sql-history — restore surface and resilience', () => {
  it('hands back the exact SQL that was run, formatting included', () => {
    const sql = 'SELECT status,\n       COUNT(*) AS n\n  FROM orders\n GROUP BY status';
    push(sql, 3);
    expect(readSqlHistory()[0].sql).toBe(sql);
  });

  it('clears everything', () => {
    push('SELECT 1');
    clearSqlHistory();
    expect(readSqlHistory()).toEqual([]);
  });

  it('reads a corrupt or wrongly-shaped value as an empty history', () => {
    globalThis.sessionStorage.setItem(SQL_HISTORY_KEY, 'not json');
    expect(readSqlHistory()).toEqual([]);

    globalThis.sessionStorage.setItem(SQL_HISTORY_KEY, '{"nope": true}');
    expect(readSqlHistory()).toEqual([]);

    // A partially valid array keeps only the entries it can trust.
    globalThis.sessionStorage.setItem(
      SQL_HISTORY_KEY,
      JSON.stringify([
        { hash: 'abc', sql: 'SELECT 1', datasourceUlid: null, ranAt: 'x', rowCount: 1 },
        { sql: 'SELECT 2' },
        null,
      ]),
    );
    expect(readSqlHistory().map((entry) => entry.sql)).toEqual(['SELECT 1']);
  });

  it('survives a storage that rejects writes', () => {
    Object.defineProperty(globalThis, 'sessionStorage', {
      value: makeStorage(true),
      configurable: true,
      writable: true,
    });

    // The push still reports the list the caller should render.
    expect(push('SELECT 1').map((entry) => entry.sql)).toEqual(['SELECT 1']);
  });

  it('is inert when there is no storage at all', () => {
    Reflect.deleteProperty(globalThis, 'sessionStorage');

    expect(readSqlHistory()).toEqual([]);
    // The push still describes what the caller should render; only the
    // PERSISTED history stays empty.
    expect(push('SELECT 1').map((entry) => entry.sql)).toEqual(['SELECT 1']);
    expect(readSqlHistory()).toEqual([]);
    expect(() => clearSqlHistory()).not.toThrow();
  });
});
