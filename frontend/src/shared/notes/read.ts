/**
 * The Markdown of the texts of a dashboard, read once for the studio, an embed, a public link
 * and the pages of the server. A dashboard must not bring the parser of the assistant only to
 * draw a heading.
 *
 * Supported, on purpose nothing more:
 *   #..###### headings · - / * / 1. lists · > quote · --- rule
 *   **bold** · *italic* / _italic_ · `code` · [text](http(s)://url)
 *   ``` code ``` · | tables | · ![text](picture:ulid), one attached to the dashboard
 * Everything else is text as it is, HTML included.
 */
import { type Fill, markAt } from '../filters/filters';

export interface Run {
  text: string;
  bold?: boolean;
  italic?: boolean;
  code?: boolean;
  /** Always http or https. */
  href?: string;
}

export type Paragraph =
  | { kind: 'text'; runs: Run[] }
  | { kind: 'quote'; runs: Run[] }
  | { kind: 'heading'; level: number; runs: Run[] }
  | { kind: 'list'; isOrdered: boolean; items: Run[][] }
  | { kind: 'rule' }
  | { kind: 'code'; text: string }
  | { kind: 'table'; align: Align[]; head: Run[][]; rows: Run[][][] }
  /** `picture` is the ulid of the file. */
  | { kind: 'picture'; picture: string; text: string };

export type Align = 'left' | 'center' | 'right';

const PICTURE = /^\s*!\[([^\]]*)\]\(picture:([0-9a-z]{26})\)\s*$/;
const FENCE = /^\s*```/;
const COLUMN = /^:?-+:?$/;

/** The cells of a line of a table. A bar that is part of the text comes as \\|. */
const cellsOf = (line: string): string[] =>
  line
    .trim()
    .replace(/^\|/, '')
    .replace(/(?<!\\)\|$/, '')
    .split(/(?<!\\)\|/)
    .map((cell) => cell.trim().replace(/\\\|/g, '|'));

const alignOf = (rule: string): Align => {
  if (!rule.endsWith(':')) return 'left';
  return rule.startsWith(':') ? 'center' : 'right';
};

/** The styles of one line. A mark without its pair stays as it was written. */
function readRuns(source: string): Run[] {
  const runs: Run[] = [];
  let plain = '';
  const flush = () => {
    if (plain !== '') runs.push({ text: plain });
    plain = '';
  };

  for (let i = 0; i < source.length;) {
    const rest = source.slice(i);
    const mark = markAt(rest);
    if (mark) {
      plain += mark;
      i += mark.length;
      continue;
    }
    const code = /^`([^`]+)`/.exec(rest);
    const link = /^\[([^\]]*)\]\(([^)\s]+)\)/.exec(rest);
    const bold = /^\*\*([^*]+)\*\*/.exec(rest);
    const italic = /^\*([^*]+)\*/.exec(rest) ?? /^_((?:\{\{[^{}]*\}\}|[^_])+)_/.exec(rest);
    const found = code ?? link ?? bold ?? italic;
    if (!found) {
      plain += source[i];
      i += 1;
      continue;
    }
    flush();
    if (code) runs.push({ text: code[1], code: true });
    else if (link) {
      const isWeb = /^https?:\/\//i.test(link[2]);
      runs.push({ text: link[1] || link[2], ...(isWeb ? { href: link[2] } : {}) });
    } else if (bold) runs.push({ text: bold[1], bold: true });
    else runs.push({ text: found[1], italic: true });
    i += found[0].length;
  }
  flush();
  return runs;
}

/**
 * Blank lines separate the paragraphs. The values of the filters go in after the text was
 * read, so nothing in them is a style or a link.
 */
export function readMarkdown(source: string, fill: Fill = (text) => text): Paragraph[] {
  const read = (text: string) =>
    readRuns(text).map((run) => (run.code ? run : { ...run, text: fill(run.text) }));
  const paragraphs: Paragraph[] = [];
  let isListOpen = false;

  const all = source.replace(/\r\n?/g, '\n').split('\n');
  for (let at = 0; at < all.length; at += 1) {
    const line = all[at]!.trimEnd();
    if (FENCE.test(line)) {
      const end = all.findIndex((other, i) => i > at && FENCE.test(other));
      const last = end < 0 ? all.length : end;
      paragraphs.push({ kind: 'code', text: all.slice(at + 1, last).join('\n') });
      at = last;
      isListOpen = false;
      continue;
    }
    const rules = line.includes('|') ? cellsOf(all[at + 1] ?? '') : [];
    if (rules.length === cellsOf(line).length && rules.every((rule) => COLUMN.test(rule))) {
      const rows: Run[][][] = [];
      for (at += 2; all[at]?.includes('|'); at += 1) {
        const cells = cellsOf(all[at]!);
        rows.push(rules.map((_, i) => read(cells[i] ?? '')));
      }
      at -= 1;
      paragraphs.push({
        kind: 'table',
        align: rules.map(alignOf),
        head: cellsOf(line).map((cell) => read(cell)),
        rows,
      });
      isListOpen = false;
      continue;
    }
    const picture = PICTURE.exec(line);
    if (picture) {
      paragraphs.push({ kind: 'picture', picture: picture[2]!, text: fill(picture[1]!) });
      isListOpen = false;
      continue;
    }
    const bullet = /^\s*[-*]\s+(.*)$/.exec(line);
    const ordered = /^\s*\d+[.)]\s+(.*)$/.exec(line);
    const item = bullet ?? ordered;
    if (item) {
      const isOrdered = ordered !== null;
      const last = isListOpen ? paragraphs.at(-1) : undefined;
      if (last?.kind === 'list' && last.isOrdered === isOrdered) last.items.push(read(item[1]));
      else paragraphs.push({ kind: 'list', isOrdered, items: [read(item[1])] });
      isListOpen = true;
      continue;
    }

    isListOpen = false;
    if (line.trim() === '') continue;
    const heading = /^(#{1,6})\s+(.*)$/.exec(line);
    const quote = /^\s*>\s?(.*)$/.exec(line);
    if (/^\s*(---|\*\*\*|___)\s*$/.test(line)) paragraphs.push({ kind: 'rule' });
    else if (heading) {
      paragraphs.push({ kind: 'heading', level: heading[1].length, runs: read(heading[2]) });
    } else if (quote) paragraphs.push({ kind: 'quote', runs: read(quote[1]) });
    else paragraphs.push({ kind: 'text', runs: read(line) });
  }
  return paragraphs;
}
