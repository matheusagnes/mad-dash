/** A browser authentication boundary; independent of stores and transports. */
let revision = 0;
let controller = new AbortController();
const resets = new Set<() => void>();

export const sessionRevision = () => revision;
export const sessionSignal = () => controller.signal;

export function assertSession(expected: number): void {
  if (expected !== revision) throw new DOMException('Authentication session changed', 'AbortError');
}

/** Loaded feature stores register cleanup without making auth import every feature. */
export function onSessionReset(reset: () => void): () => void {
  resets.add(reset);
  return () => {
    resets.delete(reset);
  };
}

export function advanceSession(): number {
  revision += 1;
  const previous = controller;
  controller = new AbortController();
  previous.abort();
  for (const reset of resets) reset();
  return revision;
}
