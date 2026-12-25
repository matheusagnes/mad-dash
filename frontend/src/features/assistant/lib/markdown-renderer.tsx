/**
 * The actual react-markdown pipeline — loaded LAZILY (see markdown.tsx).
 *
 * This module is the reason for the split: react-markdown + remark-gfm +
 * micromark are ~157KB raw / ~47KB gzipped, and the dock mounts on every
 * studio screen from StudioLayout. Keeping the parser in the eager `main`
 * entry would put it on the critical path of page loads that never open the
 * assistant, let alone read an answer from it.
 *
 * Safety note that must survive any edit here: react-markdown does NOT pass
 * raw HTML through unless a `rehype-raw` plugin is installed, and none is. A
 * model that echoes `<script>` renders it as text.
 *
 * The `components` map is tuned for a NARROW dock (280-640px): headings scale
 * down to body size, tables scroll horizontally inside their own container so
 * the transcript itself never gains a horizontal scrollbar, and code blocks do
 * the same.
 */
import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';

const REMARK_PLUGINS = [remarkGfm];

const COMPONENTS: Components = {
  p: ({ children }) => <p className="my-1.5 first:mt-0 last:mb-0">{children}</p>,

  // Dock-scale headings: h1 is barely larger than the body text on purpose —
  // an agent answer is a chat message, not a document.
  h1: ({ children }) => <h1 className="mb-1 mt-3 text-sm font-semibold first:mt-0">{children}</h1>,
  h2: ({ children }) => <h2 className="mb-1 mt-3 text-xs font-semibold first:mt-0">{children}</h2>,
  h3: ({ children }) => <h3 className="mb-1 mt-2 text-xs font-semibold first:mt-0">{children}</h3>,
  h4: ({ children }) => (
    <h4 className="mb-1 mt-2 text-xs font-semibold text-muted-foreground first:mt-0">{children}</h4>
  ),
  h5: ({ children }) => (
    <h5 className="mb-1 mt-2 text-xs font-semibold text-muted-foreground first:mt-0">{children}</h5>
  ),
  h6: ({ children }) => (
    <h6 className="mb-1 mt-2 text-xs font-semibold text-muted-foreground first:mt-0">{children}</h6>
  ),

  ul: ({ children }) => <ul className="my-1.5 ml-4 list-disc space-y-0.5">{children}</ul>,
  ol: ({ children }) => <ol className="my-1.5 ml-4 list-decimal space-y-0.5">{children}</ol>,
  li: ({ children }) => <li className="pl-0.5">{children}</li>,

  blockquote: ({ children }) => (
    <blockquote className="my-1.5 border-l-2 border-border pl-2 italic text-muted-foreground">
      {children}
    </blockquote>
  ),

  a: ({ href, children }) => (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="text-primary underline underline-offset-2"
    >
      {children}
    </a>
  ),

  // Never an <img>: the browser fetches its address without a click, and an answer may
  // repeat what somebody wrote in the data to send the rest of it to another site.
  img: ({ alt }) => (alt ? <span>{alt}</span> : null),

  hr: () => <hr className="my-2 border-border" />,

  code: ({ className, children }) => {
    const text = String(children ?? '');
    // react-markdown v10 no longer passes `inline`: a fenced block carries a
    // `language-*` class or spans multiple lines, everything else is a span.
    const fenced = /language-/.test(className ?? '') || text.includes('\n');

    if (!fenced) {
      return (
        <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em]">{children}</code>
      );
    }

    return (
      <pre className="my-1.5 overflow-x-auto rounded-md bg-muted p-2 font-mono text-[11px] leading-relaxed">
        <code className={className}>{children}</code>
      </pre>
    );
  },
  // `code` above emits its own <pre> for fenced blocks — a passthrough here
  // keeps them from being wrapped twice.
  pre: ({ children }) => <>{children}</>,

  // GFM tables: the dock is narrow and a schema table is not, so the scroll
  // lives INSIDE this container. Cells are text-xs with tight padding.
  table: ({ children }) => (
    <div className="my-2 overflow-x-auto rounded-md border border-border">
      <table className="w-full border-collapse text-xs">{children}</table>
    </div>
  ),
  thead: ({ children }) => <thead className="bg-muted/60">{children}</thead>,
  th: ({ children }) => (
    <th className="whitespace-nowrap border-b border-border px-2 py-1 text-left font-semibold">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="border-b border-border/60 px-2 py-1 align-top">{children}</td>
  ),

  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  em: ({ children }) => <em className="italic">{children}</em>,
  del: ({ children }) => <del className="text-muted-foreground line-through">{children}</del>,

  // GFM task lists: the checkbox is informational, never editable here.
  input: ({ type, checked }) =>
    type === 'checkbox' ? (
      <input
        type="checkbox"
        checked={checked === true}
        readOnly
        className="mr-1 h-3 w-3 translate-y-px accent-primary"
      />
    ) : null,
};

/**
 * `display: contents` so the wrapper is a pure marker: the parts map straight
 * onto MessageBubble's layout exactly as it did before the split, and tests
 * have something to await once the chunk has landed.
 */
export default function MarkdownRenderer({ text }: { text: string }) {
  return (
    <div className="contents" data-testid="assistant-markdown">
      <ReactMarkdown remarkPlugins={REMARK_PLUGINS} components={COMPONENTS}>
        {text}
      </ReactMarkdown>
    </div>
  );
}
