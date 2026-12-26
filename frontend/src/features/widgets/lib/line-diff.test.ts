import { describe, expect, it } from 'vitest';
import { diffLines } from './line-diff';

const written = (before: string, after: string) =>
  diffLines(before, after).map(
    ({ kind, text }) => `${{ same: ' ', added: '+', removed: '-' }[kind]}${text}`,
  );

describe('diffLines', () => {
  it('keeps what both have and shows what goes and what comes', () => {
    expect(
      written('SELECT a\nFROM t\nLIMIT 5', 'SELECT a, b\nFROM t\nWHERE a > 1\nLIMIT 5'),
    ).toEqual(['-SELECT a', '+SELECT a, b', ' FROM t', '+WHERE a > 1', ' LIMIT 5']);
  });

  it('has no line of an empty text', () => {
    expect(written('', 'SELECT 1')).toEqual(['+SELECT 1']);
    expect(written('SELECT 1', '')).toEqual(['-SELECT 1']);
    expect(written('', '')).toEqual([]);
  });
});
