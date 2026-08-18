/**
 * Generic Server-Sent Events frame reader.
 *
 * Byte-level framing only — it knows nothing about the payload schema. The
 * assistant transport pipes the yielded strings into `protocol.ts`, which maps
 * them onto typed events.
 *
 * Handled here (and nowhere else):
 * - partial chunks: a `data:` line split across two reads is buffered until
 *   the newline arrives;
 * - the SSE multi-line rule: consecutive `data:` lines belong to ONE event and
 *   are joined with `\n`; a blank line dispatches the event;
 * - `\r\n` line endings (some proxies rewrite them);
 * - `[DONE]` sentinel and comment/other fields (`event:`, `id:`, `: ping`)
 *   which are skipped;
 * - a trailing event with no final blank line (flushed when the body ends).
 */

/** Reads an SSE body and yields the raw `data` payload of each event. */
export async function* readSseFrames(
  stream: ReadableStream<Uint8Array>,
): AsyncGenerator<string, void, undefined> {
  const reader = stream.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let pending: string[] = [];

  /** Joins the collected `data:` lines and yields them unless empty/[DONE]. */
  const flush = (): string | null => {
    if (pending.length === 0) return null;
    const payload = pending.join('\n');
    pending = [];
    const trimmed = payload.trim();
    if (trimmed === '' || trimmed === '[DONE]') return null;
    return payload;
  };

  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;

      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split('\n');
      // The last element is either '' (chunk ended on a newline) or a partial
      // line — either way it stays in the buffer for the next read.
      buffer = lines.pop() ?? '';

      for (const rawLine of lines) {
        const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine;

        if (line === '') {
          const frame = flush();
          if (frame !== null) yield frame;
          continue;
        }
        if (!line.startsWith('data:')) continue; // event:/id:/retry:/comments
        // `data: x` and `data:x` are both legal; only ONE leading space is
        // part of the field separator.
        const chunk = line.slice(5);
        pending.push(chunk.startsWith(' ') ? chunk.slice(1) : chunk);
      }
    }

    // The body ended: a last line without its newline, then the open event.
    const tail = buffer.endsWith('\r') ? buffer.slice(0, -1) : buffer;
    if (tail.startsWith('data:')) {
      const chunk = tail.slice(5);
      pending.push(chunk.startsWith(' ') ? chunk.slice(1) : chunk);
    }
    const last = flush();
    if (last !== null) yield last;
  } finally {
    // Releasing lets an aborted fetch tear the body down immediately.
    reader.releaseLock();
  }
}
