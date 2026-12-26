// Minimal, dependency-free markdown renderer for dashboard text cards.
//
// Deliberately NOT the assistant's react-markdown component: a dashboard —
// including the published, read-only one — must not pull the assistant's lazy
// markdown chunk (react-markdown + remark-gfm) just to draw a heading. The
// embed keeps its own byte-for-byte twin under src/embed/lib/markdown.tsx
// (it may not import from @/features at all).
//
// Supported, on purpose nothing more:
//   #..###### headings · - / * / 1. lists · > quote · --- rule
//   **bold** · *italic* / _italic_ · `code` · [text](http(s)://url)
// Everything else is literal text. No raw HTML is ever interpreted: the source
// only ever becomes React text nodes, so a text card cannot inject markup.
import type { ReactNode } from 'react';
import { type Fill, markAt } from '@/shared/filters/filters';

type Inline = { text: string; bold?: boolean; italic?: boolean; code?: boolean; href?: string };

/** Only http(s) links become anchors — never javascript:/data: URLs. */
function safeHref(url: string): string | null {
  return /^https?:\/\//i.test(url) ? url : null;
}

/**
 * Splits one line into styled runs. Single pass, longest-marker-first, so
 * `**a**` never reads as two italics and an unmatched marker stays literal.
 */
function parseInline(source: string): Inline[] {
  const runs: Inline[] = [];
  let buffer = '';
  let i = 0;

  const flush = () => {
    if (buffer !== '') runs.push({ text: buffer });
    buffer = '';
  };

  while (i < source.length) {
    const rest = source.slice(i);

    const mark = markAt(rest);
    if (mark) {
      buffer += mark;
      i += mark.length;
      continue;
    }

    const code = /^`([^`]+)`/.exec(rest);
    if (code) {
      flush();
      runs.push({ text: code[1], code: true });
      i += code[0].length;
      continue;
    }

    const link = /^\[([^\]]*)\]\(([^)\s]+)\)/.exec(rest);
    if (link) {
      const href = safeHref(link[2]);
      flush();
      runs.push({ text: link[1] || link[2], ...(href ? { href } : {}) });
      i += link[0].length;
      continue;
    }

    const bold = /^\*\*([^*]+)\*\*/.exec(rest);
    if (bold) {
      flush();
      runs.push({ text: bold[1], bold: true });
      i += bold[0].length;
      continue;
    }

    const italic = /^\*([^*]+)\*/.exec(rest) ?? /^_((?:\{\{[^{}]*\}\}|[^_])+)_/.exec(rest);
    if (italic) {
      flush();
      runs.push({ text: italic[1], italic: true });
      i += italic[0].length;
      continue;
    }

    buffer += source[i];
    i += 1;
  }

  flush();
  return runs;
}

function renderInline(source: string, keyPrefix: string, fill: Fill): ReactNode[] {
  return parseInline(source).map((run, i) => {
    const key = `${keyPrefix}-${i}`;
    if (run.code) {
      return (
        <code key={key} className="rounded bg-muted px-1 py-px font-mono text-[0.85em]">
          {run.text}
        </code>
      );
    }
    let node: ReactNode = fill(run.text);
    if (run.bold) node = <strong key={`${key}b`}>{node}</strong>;
    if (run.italic) node = <em key={`${key}i`}>{node}</em>;
    if (run.href) {
      return (
        <a
          key={key}
          href={run.href}
          target="_blank"
          rel="noreferrer noopener"
          className="text-primary underline underline-offset-2"
        >
          {node}
        </a>
      );
    }
    return <span key={key}>{node}</span>;
  });
}

const HEADING_CLASS = [
  'text-2xl font-bold',
  'text-xl font-bold',
  'text-lg font-semibold',
  'text-base font-semibold',
  'text-sm font-semibold',
  'text-sm font-medium',
];

/**
 * Markdown source → React nodes. Blank lines separate blocks. The values of the filters go in
 * after the text was read, so nothing in them is a style or a link.
 */
export function renderMarkdown(source: string, fill: Fill = (text) => text): ReactNode[] {
  const lines = source.replace(/\r\n?/g, '\n').split('\n');
  const blocks: ReactNode[] = [];

  // Consecutive list lines of the same kind fold into one <ul>/<ol>.
  let list: { ordered: boolean; items: string[] } | null = null;
  const flushList = () => {
    if (!list) return;
    const { ordered, items } = list;
    const Tag = ordered ? 'ol' : 'ul';
    blocks.push(
      <Tag
        key={`l${blocks.length}`}
        className={ordered ? 'ml-4 list-decimal space-y-0.5' : 'ml-4 list-disc space-y-0.5'}
      >
        {items.map((item, i) => (
          <li key={i}>{renderInline(item, `l${blocks.length}-${i}`, fill)}</li>
        ))}
      </Tag>,
    );
    list = null;
  };

  for (const [index, raw] of lines.entries()) {
    const line = raw.trimEnd();

    if (line.trim() === '') {
      flushList();
      continue;
    }

    const bullet = /^\s*[-*]\s+(.*)$/.exec(line);
    const ordered = /^\s*\d+[.)]\s+(.*)$/.exec(line);
    if (bullet || ordered) {
      const isOrdered = ordered !== null;
      if (list && list.ordered !== isOrdered) flushList();
      list ??= { ordered: isOrdered, items: [] };
      list.items.push((bullet ?? ordered)![1]);
      continue;
    }

    flushList();

    if (/^\s*(---|\*\*\*|___)\s*$/.test(line)) {
      blocks.push(<hr key={`r${index}`} className="my-2 border-border" />);
      continue;
    }

    const heading = /^(#{1,6})\s+(.*)$/.exec(line);
    if (heading) {
      const level = heading[1].length;
      const Tag = `h${level}` as 'h1';
      blocks.push(
        <Tag key={`h${index}`} className={HEADING_CLASS[level - 1]}>
          {renderInline(heading[2], `h${index}`, fill)}
        </Tag>,
      );
      continue;
    }

    const quote = /^\s*>\s?(.*)$/.exec(line);
    if (quote) {
      blocks.push(
        <blockquote
          key={`q${index}`}
          className="border-l-2 border-border pl-2 text-muted-foreground"
        >
          {renderInline(quote[1], `q${index}`, fill)}
        </blockquote>,
      );
      continue;
    }

    blocks.push(<p key={`p${index}`}>{renderInline(line, `p${index}`, fill)}</p>);
  }

  flushList();
  return blocks;
}
