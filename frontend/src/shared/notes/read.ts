/**
 * The Markdown of the texts of a dashboard, read once for the studio, an embed, a public link
 * and the pages of the server. A dashboard must not bring the parser of the assistant only to
 * draw a heading.
 *
 * Supported, on purpose nothing more:
 *   #..###### headings · - / * / 1. lists · > quote · --- rule
 *   **bold** · *italic* / _italic_ · `code` · [text](http(s)://url)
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
  | { kind: 'rule' };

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

  for (const raw of source.replace(/\r\n?/g, '\n').split('\n')) {
    const line = raw.trimEnd();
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
