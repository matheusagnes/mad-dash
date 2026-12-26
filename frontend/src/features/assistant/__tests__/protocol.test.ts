import { describe, expect, it } from 'vitest';
import { createProtocolParser, parseAssistantStream, type AssistantEvent } from '../protocol';

/** Feeds already-serialized parts through a fresh parser. */
function run(...frames: Record<string, unknown>[]): AssistantEvent[] {
  const parser = createProtocolParser();
  return frames.flatMap((frame) => parser.push(JSON.stringify(frame)));
}

describe('protocol parser — text', () => {
  it('maps text-delta parts and keeps their part id', () => {
    const events = run(
      { type: 'text-start', id: 't1' },
      { type: 'text-delta', id: 't1', delta: 'Cri' },
      { type: 'text-delta', id: 't1', delta: 'ando' },
      { type: 'text-end', id: 't1' },
    );
    expect(events).toEqual([
      { type: 'text-delta', id: 't1', delta: 'Cri' },
      { type: 'text-delta', id: 't1', delta: 'ando' },
    ]);
  });

  it('accumulates deltas of the same id into one text when folded', () => {
    const events = run(
      { type: 'text-delta', id: 't1', delta: 'a' },
      { type: 'text-delta', id: 't1', delta: 'b' },
      { type: 'text-delta', id: 't1', delta: 'c' },
    );
    const text = events
      .filter((event) => event.type === 'text-delta')
      .map((event) => event.delta)
      .join('');
    expect(text).toBe('abc');
  });

  it('accepts the v4 textDelta field name', () => {
    expect(run({ type: 'text-delta', id: 't1', textDelta: 'oi' })).toEqual([
      { type: 'text-delta', id: 't1', delta: 'oi' },
    ]);
  });

  it('drops empty deltas', () => {
    expect(run({ type: 'text-delta', id: 't1', delta: '' })).toEqual([]);
  });
});

describe('protocol parser — tools', () => {
  it('emits tool-call-start from tool-input-start', () => {
    expect(run({ type: 'tool-input-start', toolCallId: 'c1', toolName: 'create_widget' })).toEqual([
      { type: 'tool-call-start', toolCallId: 'c1', toolName: 'create_widget' },
    ]);
  });

  it('carries the input on tool-input-available', () => {
    const events = run(
      { type: 'tool-input-start', toolCallId: 'c1', toolName: 'create_widget' },
      { type: 'tool-input-available', toolCallId: 'c1', toolName: 'create_widget', input: { name: 'Vendas' } },
    );
    expect(events[1]).toEqual({
      type: 'tool-input',
      toolCallId: 'c1',
      toolName: 'create_widget',
      input: { name: 'Vendas' },
    });
  });

  it('remembers the tool name so tool-output-available can be attributed', () => {
    const events = run(
      { type: 'tool-input-start', toolCallId: 'c1', toolName: 'create_widget' },
      { type: 'tool-input-available', toolCallId: 'c1', input: { name: 'Vendas' } },
      { type: 'tool-output-available', toolCallId: 'c1', output: { ulid: '01JZ0000000000000000000001' } },
    );
    expect(events.at(-1)).toEqual({
      type: 'tool-result',
      toolCallId: 'c1',
      toolName: 'create_widget',
      output: { ulid: '01JZ0000000000000000000001' },
      input: { name: 'Vendas' },
      isError: false,
    });
  });

  it('maps tool-output-error onto an errored tool-result', () => {
    const events = run(
      { type: 'tool-input-start', toolCallId: 'c1', toolName: 'create_widget' },
      { type: 'tool-output-error', toolCallId: 'c1', errorText: 'validation.failed' },
    );
    expect(events.at(-1)).toMatchObject({
      type: 'tool-result',
      toolName: 'create_widget',
      output: 'validation.failed',
      isError: true,
    });
  });

  it('maps tool-output-denied onto tool-denied', () => {
    const events = run(
      { type: 'tool-input-start', toolCallId: 'c1', toolName: 'delete_widget' },
      { type: 'tool-output-denied', toolCallId: 'c1' },
    );
    expect(events.at(-1)).toEqual({
      type: 'tool-denied',
      toolCallId: 'c1',
      toolName: 'delete_widget',
    });
  });

  it('synthesizes a start for the v4 tool-call/tool-result pair', () => {
    const events = run(
      { type: 'tool-call', toolCallId: 'c1', toolName: 'delete_widget', args: { ulid: 'x' } },
      { type: 'tool-result', toolCallId: 'c1', result: { ok: true } },
    );
    expect(events[0]).toEqual({ type: 'tool-call-start', toolCallId: 'c1', toolName: 'delete_widget' });
    expect(events.at(-1)).toMatchObject({
      type: 'tool-result',
      toolName: 'delete_widget',
      output: { ok: true },
    });
  });
});

describe('protocol parser — approvals', () => {
  it('enriches tool-approval-request with the remembered tool name and args', () => {
    const events = run(
      { type: 'tool-input-start', toolCallId: 'c9', toolName: 'delete_widget' },
      { type: 'tool-input-available', toolCallId: 'c9', input: { ulid: 'W1' } },
      { type: 'tool-approval-request', toolCallId: 'c9', approvalId: 'ap-1', isAutomatic: false },
    );
    expect(events.at(-1)).toEqual({
      type: 'approval-request',
      approvalId: 'ap-1',
      toolCallId: 'c9',
      toolName: 'delete_widget',
      args: { ulid: 'W1' },
      subject: undefined,
    });
  });

  it('falls back to the toolCallId when no approvalId is sent', () => {
    const events = run({ type: 'tool-approval-request', toolCallId: 'c9', toolName: 'delete_dataset' });
    expect(events[0]).toMatchObject({ type: 'approval-request', approvalId: 'c9', toolName: 'delete_dataset' });
  });

  it('keeps the name that the server read', () => {
    const events = run({
      type: 'tool-approval-request',
      toolCallId: 'c9',
      approvalId: 'ap-2',
      toolName: 'delete_dashboard',
      subject: 'Vendas',
    });
    expect(events[0]).toMatchObject({ subject: 'Vendas' });
  });
});

describe('protocol parser — lifecycle and tolerance', () => {
  it('maps finish and error parts', () => {
    expect(run({ type: 'finish' })).toEqual([{ type: 'finish' }]);
    expect(run({ type: 'error', errorText: 'boom' })).toEqual([{ type: 'error', message: 'boom' }]);
  });

  it('reads the conversation id from a data-conversation part', () => {
    expect(run({ type: 'data-conversation', data: { id: 'conv-7' } })).toEqual([
      { type: 'conversation', conversationId: 'conv-7' },
    ]);
  });

  it('ignores unknown part types instead of throwing', () => {
    const events = run(
      { type: 'start', messageId: 'm1' },
      { type: 'start-step' },
      { type: 'reasoning-delta', id: 'r1', delta: 'hmm' },
      { type: 'source-url', url: 'https://x' },
      { type: 'data-whatever', data: { x: 1 } },
      { type: 'finish-step' },
      { type: 'some-future-part' },
    );
    expect(events).toEqual([]);
  });

  it('ignores malformed JSON and non-object frames', () => {
    const parser = createProtocolParser();
    expect(parser.push('{not json')).toEqual([]);
    expect(parser.push('[1,2,3]')).toEqual([]);
    expect(parser.push('null')).toEqual([]);
    expect(parser.push('{"noType":true}')).toEqual([]);
  });

  it('streams frames through parseAssistantStream keeping parser state', async () => {
    async function* frames() {
      yield JSON.stringify({ type: 'tool-input-start', toolCallId: 'c1', toolName: 'create_dataset' });
      yield JSON.stringify({ type: 'tool-output-available', toolCallId: 'c1', output: { ok: true } });
      yield JSON.stringify({ type: 'finish' });
    }
    const events: AssistantEvent[] = [];
    for await (const event of parseAssistantStream(frames())) events.push(event);
    expect(events.map((event) => event.type)).toEqual(['tool-call-start', 'tool-result', 'finish']);
    expect(events[1]).toMatchObject({ toolName: 'create_dataset' });
  });
});
