import type { ReactNode } from 'react';
import type { Fill } from '../filters/filters';
import { readMarkdown, type Run } from './read';

export interface MarkdownClasses {
  code: string;
  link: string;
  rule: string;
  quote: string;
  list: (isOrdered: boolean) => string;
  heading: (level: number) => string;
}

/** The ones of the embed and of the public page, in their stylesheets. */
const CLASSES: MarkdownClasses = {
  code: 'emd-code',
  link: 'emd-link',
  rule: 'emd-rule',
  quote: 'emd-quote',
  list: () => 'emd-list',
  heading: (level) => `emd-h emd-h${level}`,
};

function Runs({ runs, classes }: { runs: Run[]; classes: MarkdownClasses }) {
  return runs.map((run, i) => {
    if (run.code) {
      return (
        <code key={i} className={classes.code}>
          {run.text}
        </code>
      );
    }
    let node: ReactNode = run.text;
    if (run.bold) node = <strong>{node}</strong>;
    if (run.italic) node = <em>{node}</em>;
    if (!run.href) return <span key={i}>{node}</span>;
    return (
      <a key={i} href={run.href} target="_blank" rel="noreferrer noopener" className={classes.link}>
        {node}
      </a>
    );
  });
}

/** A text of a dashboard. It only ever becomes text nodes, so nothing in it is HTML. */
export function Markdown({
  text,
  fill,
  classes = CLASSES,
}: {
  text: string;
  fill?: Fill;
  classes?: MarkdownClasses;
}) {
  return readMarkdown(text, fill).map((it, i) => {
    if (it.kind === 'rule') return <hr key={i} className={classes.rule} />;
    if (it.kind === 'list') {
      const Tag = it.isOrdered ? 'ol' : 'ul';
      return (
        <Tag key={i} className={classes.list(it.isOrdered)}>
          {it.items.map((runs, j) => (
            <li key={j}>
              <Runs runs={runs} classes={classes} />
            </li>
          ))}
        </Tag>
      );
    }
    const runs = <Runs runs={it.runs} classes={classes} />;
    if (it.kind === 'quote') {
      return (
        <blockquote key={i} className={classes.quote}>
          {runs}
        </blockquote>
      );
    }
    if (it.kind === 'text') return <p key={i}>{runs}</p>;
    const Tag = `h${it.level}` as 'h1';
    return (
      <Tag key={i} className={classes.heading(it.level)}>
        {runs}
      </Tag>
    );
  });
}
