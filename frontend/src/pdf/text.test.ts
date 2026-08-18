import { describe, expect, it } from 'vitest';
import { pdfLiteral, textWidth, toWinAnsi, truncateToWidth, wrapText, winAnsiByte } from './text';

describe('pdf/text — WinAnsi encoding', () => {
  it('passes ASCII and Latin-1 through unchanged', () => {
    expect(toWinAnsi('Receita')).toBe('Receita');
    // pt-BR accents live in Latin-1 and map to themselves.
    expect(toWinAnsi('Relatório').charCodeAt(5)).toBe(0xf3);
    expect(toWinAnsi('Año').charCodeAt(1)).toBe(0xf1);
  });

  it('maps the typographic block into 0x80-0x9F', () => {
    expect(winAnsiByte(0x2026)).toBe(0x85); // …
    expect(winAnsiByte(0x2014)).toBe(0x97); // —
    expect(winAnsiByte(0x20ac)).toBe(0x80); // €
  });

  it('degrades anything unmappable to a question mark, never a stray byte', () => {
    expect(toWinAnsi('売上')).toBe('??');
    expect(toWinAnsi('📊 KPI')).toBe('? KPI');
    for (const char of toWinAnsi('日本語 — €')) {
      expect(char.charCodeAt(0)).toBeLessThan(256);
    }
  });

  it('collapses tabs and newlines so a literal never breaks the syntax', () => {
    expect(toWinAnsi('a\tb\nc')).toBe('a b c');
  });

  it('escapes the three PDF string metacharacters', () => {
    expect(pdfLiteral('a(b)c\\d')).toBe('a\\(b\\)c\\\\d');
    expect(pdfLiteral('plain')).toBe('plain');
  });
});

describe('pdf/text — metrics', () => {
  it('measures wider strings as wider', () => {
    expect(textWidth('MMMM', 10)).toBeGreaterThan(textWidth('iiii', 10));
    expect(textWidth('abc', 20)).toBeCloseTo(textWidth('abc', 10) * 2, 5);
    expect(textWidth('abc', 10, true)).toBeGreaterThan(textWidth('abc', 10));
  });

  it('measures an accented letter like its base letter', () => {
    expect(textWidth('á', 10)).toBeCloseTo(textWidth('a', 10), 5);
  });

  it('truncates to fit, with an ellipsis', () => {
    const long = 'Receita bruta por país e canal de venda';
    const cut = truncateToWidth(long, 9, 60);

    expect(cut.endsWith('…')).toBe(true);
    expect(textWidth(cut, 9)).toBeLessThanOrEqual(60);
    expect(truncateToWidth('ok', 9, 60)).toBe('ok');
    // Not even the ellipsis fits: nothing is drawn rather than an overflow.
    expect(truncateToWidth(long, 9, 1)).toBe('');
  });

  it('wraps greedily and folds the overflow into the last line', () => {
    const lines = wrapText('um dois tres quatro cinco seis sete oito nove dez', 9, 40, 2);

    expect(lines).toHaveLength(2);
    for (const line of lines) expect(textWidth(line, 9)).toBeLessThanOrEqual(40);
    expect(lines[1].endsWith('…')).toBe(true);
    expect(wrapText('   ', 9, 100)).toEqual([]);
  });
});
