import { describe, expect, it } from 'vitest';
import type { FormulaFunction, FormulaName } from '../api';
import { callAt, insertionOf, placeOf, suggestionsFor, wordAt } from '../lib/writing';

const fn = (name: string, args: string[]): FormulaFunction => ({
  name,
  group: 'text',
  arguments: args,
  in: ['field'],
});
const names: FormulaName[] = [
  { name: 'gross_total', label: 'Total bruto', type: 'number' },
  { name: 'state', label: 'Região', type: 'string' },
];

describe('what goes with a word', () => {
  it('is found by the name and by the label, without accents, the beginning first', () => {
    const functions = [fn('today', []), fn('total', ['number']), fn('text_total', [])];
    expect(suggestionsFor('tot', names, functions).map((one) => one.label)).toEqual([
      'Total bruto',
      'total',
      'text_total',
    ]);
    expect(suggestionsFor('regiao', names, functions).map((one) => one.text)).toEqual(['state']);
  });

  it('is not looked for inside a text', () => {
    expect(wordAt("a = 'pai", 8)).toBeNull();
    expect(wordAt("a = 'it''s' + tot", 17)).toEqual({ from: 14, word: 'tot' });
    expect(wordAt('Região', 6)?.word).toBe('Região');
  });
});

it('puts the cursor where the first part goes', () => {
  expect(insertionOf(fn('today', []))).toEqual({ text: 'today()', cursor: 7 });
  expect(insertionOf(fn('round', ['number']))).toEqual({ text: 'round()', cursor: 6 });
});

it('knows which argument of which function the cursor is in', () => {
  const text = "round(coalesce(a, 'x,('), 2) + 1";
  expect(callAt(text, 16)).toEqual({ name: 'coalesce', argument: 0 });
  expect(callAt(text, 22)).toEqual({ name: 'coalesce', argument: 1 });
  expect(callAt(text, 26)).toEqual({ name: 'round', argument: 1 });
  expect(callAt(text, text.length)).toBeNull();
  expect(callAt('round((a + ', 11)?.name).toBe('round');
});

it('finds the place that the server says, which counts characters', () => {
  expect(placeOf("a = '😀' x", 1, 9)).toBe(9);
  expect(placeOf('a\nbc d', 2, 4)).toBe(5);
  expect(placeOf('a', 9, 9)).toBe(1);
});
