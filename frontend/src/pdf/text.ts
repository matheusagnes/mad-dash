// WinAnsi text encoding + Helvetica metrics — everything the writer needs to
// put REAL TEXT in a PDF (not a picture of text).
//
// Why WinAnsiEncoding and the two base-14 fonts: a PDF that embeds no font
// program stays a few kilobytes and every reader on earth already has
// Helvetica. The price is the character repertoire — WinAnsi covers Latin-1
// plus the typographic block at 0x80-0x9F, which is exactly what pt-BR, en and
// es copy needs ("Relatório", "Año", "—", "…"). Anything outside it (CJK,
// emoji) degrades to '?' instead of writing a byte the reader would render as
// a random glyph or choke on.
//
// The width tables are the published Adobe AFM values for Helvetica and
// Helvetica-Bold, in 1/1000 em. They only drive wrapping and truncation, so
// the Latin-1 letters approximate through their unaccented base ("Á" measures
// as "A") — a couple of units of error in a column width, never a broken file.

/** Unicode code point → WinAnsi byte, for the 0x80-0x9F typographic block. */
const WIN_ANSI_SPECIALS: Record<number, number> = {
  0x20ac: 0x80, // €
  0x201a: 0x82,
  0x0192: 0x83,
  0x201e: 0x84,
  0x2026: 0x85, // …
  0x2020: 0x86,
  0x2021: 0x87,
  0x02c6: 0x88,
  0x2030: 0x89,
  0x0160: 0x8a,
  0x2039: 0x8b,
  0x0152: 0x8c, // Œ
  0x017d: 0x8e,
  0x2018: 0x91, // ‘
  0x2019: 0x92, // ’
  0x201c: 0x93, // “
  0x201d: 0x94, // ”
  0x2022: 0x95, // •
  0x2013: 0x96, // –
  0x2014: 0x97, // —
  0x02dc: 0x98,
  0x2122: 0x99, // ™
  0x0161: 0x9a,
  0x203a: 0x9b,
  0x0153: 0x9c, // œ
  0x017e: 0x9e,
  0x0178: 0x9f,
};

/** Every unmappable code point becomes '?' — never a stray byte. */
const FALLBACK = 0x3f;

/** The WinAnsi byte for one code point. */
export function winAnsiByte(codePoint: number): number {
  if (codePoint >= 0x20 && codePoint <= 0x7e) return codePoint;
  if (codePoint >= 0xa0 && codePoint <= 0xff) return codePoint;
  return WIN_ANSI_SPECIALS[codePoint] ?? FALLBACK;
}

/**
 * Text → a string whose char codes are all WinAnsi bytes (0-255). Tabs and
 * newlines collapse to spaces: a PDF text-showing operator draws one line, and
 * a raw newline inside a literal string would be a syntax surprise.
 */
export function toWinAnsi(text: string): string {
  let out = '';
  for (const char of text) {
    const codePoint = char.codePointAt(0) ?? FALLBACK;
    if (codePoint === 0x09 || codePoint === 0x0a || codePoint === 0x0d) {
      out += ' ';
      continue;
    }
    out += String.fromCharCode(codePoint > 0xffff ? FALLBACK : winAnsiByte(codePoint));
  }
  return out;
}

/** WinAnsi string → a PDF literal string body, with `\`, `(` and `)` escaped. */
export function pdfLiteral(text: string): string {
  return toWinAnsi(text).replace(/([\\()])/g, '\\$1');
}

// Widths for bytes 0x20-0x7E (95 entries), 1/1000 em.
const ASCII_REGULAR = [
  278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
  556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
  1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
  667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
  333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
  556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
];

const ASCII_BOLD = [
  278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
  556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
  975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
  667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
  333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
  611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
];

// Punctuation and symbols at 0xA0-0xBF (identical in both weights, near enough).
const LATIN_SYMBOLS = [
  278, 333, 556, 556, 556, 556, 260, 556, 333, 737, 370, 556, 584, 333, 737, 333,
  400, 584, 333, 333, 333, 556, 537, 278, 333, 333, 365, 556, 834, 834, 834, 611,
];

// 0xC0-0xFF measured through the unaccented base letter (see the header note).
const LATIN_BASE = 'AAAAAAECEEEEIIIIDNOOOOO+OUUUUYPsaaaaaaeceeeeiiiidnooooo+ouuuuypy';

// The typographic block: only the few that actually appear in generated copy.
const SPECIAL_WIDTHS: Record<number, number> = {
  0x85: 1000, // …
  0x91: 222,
  0x92: 222,
  0x93: 333,
  0x94: 333,
  0x95: 350,
  0x96: 556, // –
  0x97: 1000, // —
  0x99: 1000,
};

/** Width of one WinAnsi byte, in 1/1000 em. */
export function charWidth(byte: number, bold: boolean): number {
  const ascii = bold ? ASCII_BOLD : ASCII_REGULAR;
  if (byte >= 0x20 && byte <= 0x7e) return ascii[byte - 0x20];
  if (byte >= 0xa0 && byte <= 0xbf) return LATIN_SYMBOLS[byte - 0xa0];
  if (byte >= 0xc0) {
    const base = LATIN_BASE.charCodeAt(byte - 0xc0);
    return ascii[base - 0x20] ?? 556;
  }
  return SPECIAL_WIDTHS[byte] ?? 556;
}

/** Rendered width of `text` at `size` points. */
export function textWidth(text: string, size: number, bold = false): number {
  const encoded = toWinAnsi(text);
  let units = 0;
  for (let i = 0; i < encoded.length; i++) units += charWidth(encoded.charCodeAt(i), bold);
  return (units * size) / 1000;
}

/**
 * `text` shortened with an ellipsis until it fits `maxWidth`. Returns '' when
 * not even the ellipsis fits, so a caller never draws outside its column.
 */
export function truncateToWidth(text: string, size: number, maxWidth: number, bold = false): string {
  if (maxWidth <= 0) return '';
  if (textWidth(text, size, bold) <= maxWidth) return text;

  const ellipsis = '…';
  const ellipsisWidth = textWidth(ellipsis, size, bold);
  if (ellipsisWidth > maxWidth) return '';

  const chars = Array.from(text);
  let width = 0;
  let cut = 0;
  for (; cut < chars.length; cut++) {
    const next = width + textWidth(chars[cut], size, bold);
    if (next + ellipsisWidth > maxWidth) break;
    width = next;
  }
  return chars.slice(0, cut).join('').trimEnd() + ellipsis;
}

/**
 * Greedy word wrap. Overflow past `maxLines` is folded into the last line and
 * truncated there, so the caller always gets a block of a predictable height.
 */
export function wrapText(
  text: string,
  size: number,
  maxWidth: number,
  maxLines = 3,
  bold = false,
): string[] {
  const words = text.split(/\s+/).filter(Boolean);
  if (words.length === 0) return [];

  const lines: string[] = [];
  let current = '';

  for (const word of words) {
    const candidate = current === '' ? word : `${current} ${word}`;
    if (current !== '' && textWidth(candidate, size, bold) > maxWidth) {
      lines.push(current);
      current = word;
    } else {
      current = candidate;
    }
  }
  if (current !== '') lines.push(current);

  if (lines.length <= maxLines) {
    return lines.map((line) => truncateToWidth(line, size, maxWidth, bold));
  }

  const kept = lines.slice(0, maxLines - 1);
  kept.push(truncateToWidth(lines.slice(maxLines - 1).join(' '), size, maxWidth, bold));
  return kept;
}
