// Replaying a stored thread has to produce the SAME transcript the live
// stream drew, otherwise reopening a conversation loses half of what happened
// (the tool trail) or gains blank bubbles.
import { describe, expect, it } from 'vitest';
import type { ConversationDetail } from '../api';
import type { ToolPart } from '../chat-store';
import { lastUserMessageOf, messagesFromConversation } from '../history';

function detail(messages: ConversationDetail['messages']): ConversationDetail {
  return { id: 'c1', messages };
}

describe('messagesFromConversation', () => {
  it('maps user and assistant prose into text parts', () => {
    const messages = messagesFromConversation(
      detail([
        { id: 'm1', role: 'user', content: 'crie um widget' },
        { id: 'm2', role: 'assistant', content: 'Pronto.' },
      ]),
    );

    expect(messages).toHaveLength(2);
    expect(messages[0].role).toBe('user');
    expect(messages[0].parts).toEqual([{ kind: 'text', id: 'm1-t', text: 'crie um widget' }]);
    expect(messages[1].parts[0]).toMatchObject({ kind: 'text', text: 'Pronto.' });
  });

  it('rebuilds tool chips from the calls, matched to their results by id', () => {
    const [message] = messagesFromConversation(
      detail([
        {
          id: 'm1',
          role: 'assistant',
          content: 'Encontrei 1 conexão.',
          toolCalls: [
            { id: 'call_1', name: 'list_data_sources', arguments: [] },
            { id: 'call_2', name: 'get_data_source_schema', arguments: { dataSourceUlid: 'D1' } },
          ],
          toolResults: [
            { id: 'call_2', output: '{"tablesCount":2}' },
            { id: 'call_1', output: '{"count":1}' },
          ],
        },
      ]),
    );

    const tools = message.parts.filter((part): part is ToolPart => part.kind === 'tool');
    expect(tools.map((tool) => tool.toolName)).toEqual([
      'list_data_sources',
      'get_data_source_schema',
    ]);
    expect(tools.every((tool) => tool.status === 'done')).toBe(true);
    // Matched by id, NOT by position (the results arrived out of order).
    expect(tools[0].output).toBe('{"count":1}');
    expect(tools[1].output).toBe('{"tablesCount":2}');
    expect(tools[1].input).toEqual({ dataSourceUlid: 'D1' });
  });

  it('puts the tool chips before the prose, as they happened', () => {
    const [message] = messagesFromConversation(
      detail([
        {
          id: 'm1',
          role: 'assistant',
          content: 'Resumo final.',
          toolCalls: [{ id: 'call_1', name: 'list_widgets' }],
        },
      ]),
    );

    expect(message.parts.map((part) => part.kind)).toEqual(['tool', 'text']);
  });

  it('does not say that something refused or broken was done', () => {
    const outputs = [{ denied: true }, { error: { message: 'no' } }, { deleted: true }];
    const [message] = messagesFromConversation(
      detail([
        {
          id: 'm1',
          role: 'assistant',
          content: '',
          toolCalls: outputs.map((_, i) => ({ id: `c${i}`, name: 'delete_widget' })),
          toolResults: outputs.map((output, i) => ({ id: `c${i}`, output })),
        },
      ]),
    );

    expect(message.parts.map((part) => part.kind === 'tool' && part.status)).toEqual([
      'denied',
      'error',
      'done',
    ]);
  });

  it('keeps a tool call that never ran', () => {
    const [message] = messagesFromConversation(
      detail([{ id: 'm1', role: 'assistant', content: '', toolCalls: [{ id: 'c', name: 'x' }] }]),
    );

    expect(message.parts).toHaveLength(1);
    expect(message.parts[0]).toMatchObject({ kind: 'tool', status: 'denied', output: undefined });
  });

  it('skips empty rows and non-renderable roles', () => {
    const messages = messagesFromConversation(
      detail([
        { id: 'm1', role: 'system', content: 'instructions' },
        { id: 'm2', role: 'tool', content: '{"ok":true}' },
        { id: 'm3', role: 'assistant', content: '   ' },
        { id: 'm4', role: 'user', content: 'oi' },
      ]),
    );

    expect(messages.map((message) => message.role)).toEqual(['user']);
  });

  it('ignores a user row that only carries tool bookkeeping', () => {
    const messages = messagesFromConversation(
      detail([{ id: 'm1', role: 'user', content: '', toolCalls: [{ id: 'c', name: 'x' }] }]),
    );

    expect(messages).toHaveLength(0);
  });

  it('drops tool entries without an id', () => {
    const [message] = messagesFromConversation(
      detail([
        {
          id: 'm1',
          role: 'assistant',
          content: 'ok',
          toolCalls: [{ id: '', name: 'orphan' }, { id: 'c', name: 'real' }],
        },
      ]),
    );

    const tools = message.parts.filter((part): part is ToolPart => part.kind === 'tool');
    expect(tools).toHaveLength(1);
    expect(tools[0].toolName).toBe('real');
  });

  it('namespaces replayed ids so they cannot collide with live stream ids', () => {
    const messages = messagesFromConversation(
      detail([{ role: 'user', content: 'sem id' }, { id: 'm2', role: 'assistant', content: 'ok' }]),
    );

    expect(messages[0].id).toBe('h:h-0');
    expect(messages[1].id).toBe('h:m2');
    expect(messages.every((message) => message.id.startsWith('h:'))).toBe(true);
  });

  it('survives a payload with no messages array at all', () => {
    expect(messagesFromConversation({ id: 'c1' } as ConversationDetail)).toEqual([]);
  });
});

describe('lastUserMessageOf', () => {
  it('returns the newest non-empty user turn', () => {
    const messages = messagesFromConversation(
      detail([
        { id: 'm1', role: 'user', content: 'primeira' },
        { id: 'm2', role: 'assistant', content: 'ok' },
        { id: 'm3', role: 'user', content: 'segunda' },
      ]),
    );

    expect(lastUserMessageOf(messages)).toBe('segunda');
  });

  it('is null when the user never spoke', () => {
    expect(lastUserMessageOf([])).toBeNull();
  });
});
