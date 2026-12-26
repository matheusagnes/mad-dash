/**
 * What the editor knows of a text that is still being written. It looks for words and
 * parentheses only: whether the formula is right is for the server to say.
 */
import type { FormulaFunction, FormulaName } from '../api';

export interface Suggestion {
  key: string;
  text: string;
  /** Where the cursor goes, inside of the text. */
  cursor: number;
  label: string;
  detail: string;
  fn?: FormulaFunction;
}

const plain = (text: string) =>
  text
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase();

/** The word that ends at the cursor, unless it is inside a text. */
export function wordAt(text: string, cursor: number): { from: number; word: string } | null {
  const before = text.slice(0, cursor);
  if ((before.match(/'/g) ?? []).length % 2 === 1) return null;
  const word = /[\p{L}_][\p{L}\p{N}_]*$/u.exec(before)?.[0] ?? '';
  return { from: cursor - word.length, word };
}

/** What a function leaves in the text, with the cursor where its first part goes. */
export function insertionOf(fn: FormulaFunction): Pick<Suggestion, 'text' | 'cursor'> {
  if (fn.name === 'case') return { text: 'case when  then  else  end', cursor: 10 };
  if (fn.name === 'cast') return { text: 'cast( as number)', cursor: 5 };
  if (fn.arguments.length === 0) return { text: `${fn.name}()`, cursor: fn.name.length + 2 };
  return { text: `${fn.name}()`, cursor: fn.name.length + 1 };
}

export const signatureOf = (fn: FormulaFunction, say: (argument: string) => string): string =>
  `${fn.name}(${fn.arguments.map(say).join(', ')})`;

const MOST = 8;

/** The names and the functions that go with a word, the ones that begin with it first. */
export function suggestionsFor(
  word: string,
  names: FormulaName[],
  functions: FormulaFunction[],
): Suggestion[] {
  const typed = plain(word);
  const rank = (...texts: string[]) =>
    Math.min(
      ...texts.map((text) => {
        const at = plain(text).indexOf(typed);
        return at === -1 ? Infinity : at === 0 ? 0 : 1;
      }),
    );
  return [
    ...names.map((one) => ({
      rank: rank(one.name, one.label),
      key: `${one.metric ? 'metric' : 'field'} ${one.name}`,
      text: one.name,
      cursor: one.name.length,
      label: one.label,
      detail: one.name,
    })),
    ...functions.map((fn) => ({
      rank: rank(fn.name),
      key: `function ${fn.name}`,
      ...insertionOf(fn),
      label: fn.name,
      detail: '',
      fn,
    })),
  ]
    .filter((one) => one.rank !== Infinity)
    .sort((a, b) => a.rank - b.rank)
    .slice(0, MOST);
}

/** The function whose parentheses the cursor is in, and which of its arguments. */
export function callAt(text: string, cursor: number): { name: string; argument: number } | null {
  const open: Array<{ name: string; argument: number }> = [];
  let quoted = false;
  for (let i = 0; i < cursor; i++) {
    const char = text[i];
    if (char === "'") quoted = !quoted;
    if (quoted) continue;
    if (char === '(') {
      open.push({
        name: /[A-Za-z_]\w*$/.exec(text.slice(0, i))?.[0].toLowerCase() ?? '',
        argument: 0,
      });
    } else if (char === ')') open.pop();
    else if (char === ',' && open.length > 0) open[open.length - 1].argument += 1;
  }
  return open.findLast((one) => one.name !== '') ?? null;
}

/** Where a line and a column of the server are in the text. Columns count characters. */
export function placeOf(text: string, line: number, col: number): number {
  const lines = text.split('\n');
  const before = lines.slice(0, line - 1).reduce((sum, one) => sum + one.length + 1, 0);
  return Math.min(
    text.length,
    before + [...(lines[line - 1] ?? '')].slice(0, col - 1).join('').length,
  );
}
