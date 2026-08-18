/**
 * Markdown for assistant answers — the LAZY shell around the real pipeline.
 *
 * The agent answers with real GFM: comparison TABLES above all (a schema dump,
 * a connector list), plus task lists and strikethrough. The hand-rolled parser
 * this replaced had no table support, so those arrived on screen as raw pipes.
 *
 * Why the pipeline lives behind `lazy()` in `markdown-renderer.tsx` rather
 * than being imported here directly: react-markdown + remark-gfm + micromark
 * weigh ~157KB raw / ~47KB gzipped, and the dock mounts from StudioLayout on
 * every studio screen. Importing it statically put all of that in the eager
 * `main` entry — paid by every page load, including the ones that never open
 * the assistant. The dynamic import moves it to its own chunk, fetched the
 * first time the dock actually opens (`preloadMarkdown`) or, failing that, the
 * first time an assistant answer renders.
 *
 * The Suspense fallback is the RAW TEXT, not a spinner. Markdown degrades to
 * legible prose on its own, so a chunk still in flight shows the answer
 * unformatted rather than blanking it — which also means a slow network never
 * hides what the assistant said.
 *
 * `memo` is load-bearing, not cosmetic: `text` is a string, so React compares
 * it by VALUE and every already-settled message skips the whole
 * remark→rehype→React pipeline. Without it each streamed token would re-parse
 * the markdown of the entire transcript.
 */
import { Suspense, lazy, memo, type ReactNode } from 'react';

const MarkdownRenderer = lazy(() => import('./markdown-renderer'));

/** Set once the chunk has been requested — the import cache does the rest. */
let preloading: Promise<unknown> | null = null;

/**
 * Warms the markdown chunk without rendering anything. Called when the dock
 * opens, so the round-trip overlaps the (far slower) wait for the model's
 * first token and the fallback is never actually seen in practice.
 */
export function preloadMarkdown(): void {
  preloading ??= import('./markdown-renderer');
}

/** One assistant text part, rendered as markdown. Memoized per source text. */
export const AssistantMarkdown = memo(function AssistantMarkdown({ text }: { text: string }) {
  return (
    <Suspense
      fallback={
        <div className="whitespace-pre-wrap break-words" data-testid="assistant-markdown-fallback">
          {text}
        </div>
      }
    >
      <MarkdownRenderer text={text} />
    </Suspense>
  );
});

/**
 * Call-site shim kept so MessageBubble (and the tests) read the same as
 * before the pipeline swap.
 */
export function renderMarkdown(source: string): ReactNode {
  return <AssistantMarkdown text={source} />;
}
