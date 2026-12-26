import type { ReactNode } from 'react';
import type { Fill } from '../filters/filters';
import { PictureInText } from '../layout/PictureCard';
import { readMarkdown, type Run } from './read';
import './notes.css';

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
  load,
}: {
  text: string;
  fill?: Fill;
  classes?: MarkdownClasses;
  /** Brings an attached picture. Without it there is only its text. */
  load?: (picture: string) => Promise<Blob>;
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
    if (it.kind === 'code') {
      return (
        <pre key={i} className="note-code" tabIndex={0}>
          <code>{it.text}</code>
        </pre>
      );
    }
    if (it.kind === 'picture') {
      return load ? (
        <PictureInText key={i} picture={it.picture} text={it.text} load={load} />
      ) : (
        <p key={i}>{it.text}</p>
      );
    }
    if (it.kind === 'table') {
      const cell = (runs: Run[]) => <Runs runs={runs} classes={classes} />;
      return (
        <div key={i} className="note-table" tabIndex={0}>
          <table>
            <thead>
              <tr>
                {it.head.map((runs, j) => (
                  <th key={j} scope="col" style={{ textAlign: it.align[j] }}>
                    {cell(runs)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {it.rows.map((row, r) => (
                <tr key={r}>
                  {row.map((runs, j) => (
                    <td key={j} style={{ textAlign: it.align[j] }}>
                      {cell(runs)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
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
