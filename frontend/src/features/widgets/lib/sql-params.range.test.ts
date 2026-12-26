import { describe, expect, it } from 'vitest';
import { extractPlaceholders, paramDiff, suggestedParams } from './sql-params';

const used = extractPlaceholders('SELECT 1 WHERE d BETWEEN :when_from AND :when_to AND uf = :uf');

describe('ranges of dates in SQL', () => {
  it('fills a placeholder for each end', () => {
    expect(paramDiff(used, [{ name: 'when', type: 'date_range' }, { name: 'uf' }])).toEqual({
      undeclared: [],
      missing: [],
    });
  });

  it('is not whole with one end, as the server says', () => {
    expect(paramDiff(['when_from'], [{ name: 'when', type: 'date_range' }]).missing).toEqual([
      'when',
    ]);
  });

  it('is offered in place of its two ends', () => {
    expect(suggestedParams(used)).toEqual([
      { name: 'when', type: 'date_range' },
      { name: 'uf', type: 'string' },
    ]);
    expect(suggestedParams(['date_from'])).toEqual([{ name: 'date_from', type: 'string' }]);
  });
});
