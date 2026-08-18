import { describe, expect, it } from 'vitest';
import { readSseFrames } from '../sse';

const encoder = new TextEncoder();

/** Builds a body that delivers exactly the given chunks, in order. */
function streamOf(...chunks: string[]): ReadableStream<Uint8Array> {
  return new ReadableStream({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(encoder.encode(chunk));
      controller.close();
    },
  });
}

async function collect(...chunks: string[]): Promise<string[]> {
  const frames: string[] = [];
  for await (const frame of readSseFrames(streamOf(...chunks))) frames.push(frame);
  return frames;
}

describe('readSseFrames', () => {
  it('yields the payload of each data frame', async () => {
    expect(await collect('data: {"a":1}\n\ndata: {"b":2}\n\n')).toEqual(['{"a":1}', '{"b":2}']);
  });

  it('reassembles a frame split across chunk boundaries', async () => {
    expect(await collect('data: {"a"', ':1}\n', '\ndata: {"b":2}\n\n')).toEqual([
      '{"a":1}',
      '{"b":2}',
    ]);
  });

  it('splits frames even when several arrive in one chunk', async () => {
    const frames = await collect('data: 1\n\ndata: 2\n\ndata: 3\n\n');
    expect(frames).toEqual(['1', '2', '3']);
  });

  it('skips the [DONE] sentinel', async () => {
    expect(await collect('data: {"a":1}\n\ndata: [DONE]\n\n')).toEqual(['{"a":1}']);
  });

  it('joins consecutive data lines of one event with a newline', async () => {
    expect(await collect('data: line one\ndata: line two\n\n')).toEqual(['line one\nline two']);
  });

  it('ignores comments and non-data fields', async () => {
    const frames = await collect(': ping\nevent: message\nid: 7\nretry: 100\ndata: {"a":1}\n\n');
    expect(frames).toEqual(['{"a":1}']);
  });

  it('flushes a trailing frame that has no final blank line', async () => {
    expect(await collect('data: {"a":1}\n\ndata: {"b":2}')).toEqual(['{"a":1}', '{"b":2}']);
  });

  it('tolerates CRLF line endings', async () => {
    expect(await collect('data: {"a":1}\r\n\r\ndata: {"b":2}\r\n\r\n')).toEqual([
      '{"a":1}',
      '{"b":2}',
    ]);
  });

  it('keeps a payload that itself starts with a space (only one is stripped)', async () => {
    expect(await collect('data:  padded\n\n')).toEqual([' padded']);
  });

  it('yields nothing for an empty body', async () => {
    expect(await collect('')).toEqual([]);
  });
});
