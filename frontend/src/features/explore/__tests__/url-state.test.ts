import { describe, expect, it } from 'vitest';
import { decodeQuestion, encodeQuestion, stepIdAt, withCanonicalIds } from '../lib/url-state';
import { emptyQuestion, type ExploreQuestion } from '../types';

function question(overrides: Partial<ExploreQuestion> = {}): ExploreQuestion {
  return {
    source: {
      kind: 'dataset',
      datasetUlid: '01J000000000000000000000D1',
      dataSourceUlid: null,
      table: null,
    },
    viz: 'bar',
    steps: [
      {
        id: 'x',
        kind: 'filter',
        field: 'country',
        fieldType: 'string',
        op: '=',
        value: 'BR',
        value2: '',
      },
      { id: 'w', kind: 'segment', segment: 'active' },
      { id: 'y', kind: 'group', field: 'order_date', bucket: 'month' },
      { id: 'z', kind: 'aggregate', metric: 'revenue' },
      {
        id: 'c',
        kind: 'calculate',
        calculation: { name: 'y', metric: 'revenue', kind: 'change', back: 1, unit: 'year' },
      },
      { id: 'w', kind: 'sort', ref: 'revenue', dir: 'desc' },
      { id: 'v', kind: 'limit', n: 10 },
    ],
    ...overrides,
  };
}

describe('question ⇄ url token', () => {
  it('round-trips a full question (ids re-minted positionally)', () => {
    const original = question();

    expect(decodeQuestion(encodeQuestion(original))).toEqual(withCanonicalIds(original));
  });

  it('round-trips an EMPTY question', () => {
    const empty = emptyQuestion();

    const decoded = decodeQuestion(encodeQuestion(empty));

    expect(decoded).toEqual(empty);
    expect(decoded?.steps).toEqual([]);
  });

  it('round-trips a table source', () => {
    const original = question({
      source: {
        kind: 'table',
        datasetUlid: null,
        dataSourceUlid: '01J00000000000000000000001',
        table: 'order_items',
      },
      steps: [],
    });

    expect(decodeQuestion(encodeQuestion(original))?.source).toEqual(original.source);
  });

  it('survives unicode filter values and emoji', () => {
    const original = question({
      steps: [
        {
          id: 'x',
          kind: 'filter',
          field: 'name',
          fieldType: 'string',
          op: 'contains',
          value: '田中 太郎 · José Álvarez ☕',
          value2: '',
        },
      ],
    });

    const decoded = decodeQuestion(encodeQuestion(original));

    expect(decoded?.steps[0]).toEqual({ ...original.steps[0], id: stepIdAt(0) });
  });

  it('is canonical: the same question always encodes to the same token', () => {
    const a = question();
    const b = withCanonicalIds(question());

    expect(encodeQuestion(a)).toBe(encodeQuestion(b));
    // …and a decode is a fixed point.
    const token = encodeQuestion(a);
    expect(encodeQuestion(decodeQuestion(token) as ExploreQuestion)).toBe(token);
  });

  it('produces a URL-safe token (no +, / or = to escape)', () => {
    const token = encodeQuestion(question());

    expect(token).toMatch(/^[A-Za-z0-9_-]+$/);
    expect(encodeURIComponent(token)).toBe(token);
  });

  it('refuses garbage instead of half-applying it', () => {
    expect(decodeQuestion(null)).toBeNull();
    expect(decodeQuestion('')).toBeNull();
    expect(decodeQuestion('not-base64-$$$')).toBeNull();
    // Valid base64url, but not a question.
    expect(decodeQuestion(btoa('{"nope":1}').replace(/=+$/, ''))).toBeNull();
  });

  it('refuses a token from an unknown format version', () => {
    const token = btoa(JSON.stringify([99, ['dataset', 'x', '', ''], 'bar', []]))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');

    expect(decodeQuestion(token)).toBeNull();
  });

  it('drops individual steps it cannot read, keeping the rest', () => {
    const token = btoa(
      JSON.stringify([
        1,
        ['dataset', 'ds', '', ''],
        'table',
        [
          ['g', 'country', ''],
          ['?', 'junk'],
          ['a', 'revenue'],
        ],
      ]),
    )
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');

    const decoded = decodeQuestion(token);

    expect(decoded?.steps.map((step) => step.kind)).toEqual(['group', 'aggregate']);
    // Re-indexed, so ids stay collision-free after the drop.
    expect(decoded?.steps.map((step) => step.id)).toEqual([stepIdAt(0), stepIdAt(1)]);
  });

  it('falls back to the table viz when the token names an unknown one', () => {
    const token = btoa(JSON.stringify([1, ['dataset', 'ds', '', ''], 'sunburst', []]))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '');

    expect(decodeQuestion(token)?.viz).toBe('table');
  });
});
