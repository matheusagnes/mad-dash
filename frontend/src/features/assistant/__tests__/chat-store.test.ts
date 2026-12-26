import { QueryClient } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/http';
import type { ChatRequest, ChatStreamOptions, ConversationDetail } from '../api';
import { resetChatIds, useChatStore, type ToolPart } from '../chat-store';
import type { AssistantEvent } from '../protocol';
import { assistantKeys } from '../queries';

// The transport is mocked: these tests are about how the store FOLDS events,
// not about SSE framing (sse.test.ts / protocol.test.ts own that).
const openChatStream = vi.fn();
const fetchConversation = vi.fn();
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>();
  return {
    ...actual,
    openChatStream: (request: ChatRequest, options?: ChatStreamOptions) =>
      openChatStream(request, options) as AsyncGenerator<AssistantEvent>,
    assistantApi: {
      ...actual.assistantApi,
      conversation: (id: string) => fetchConversation(id) as Promise<ConversationDetail>,
    },
  };
});

const ULID = '01JZ0000000000000000000001';

/** Turns a fixed event list into the async iterable the store consumes. */
function streamOf(events: AssistantEvent[]) {
  return async function* generator() {
    for (const event of events) {
      await Promise.resolve();
      yield event;
    }
  };
}

function reset() {
  resetChatIds();
  useChatStore.setState({
    conversationId: null,
    messages: [],
    streaming: false,
    pendingApprovals: [],
    error: null,
    context: null,
    model: null,
    lastUserMessage: null,
    prefillText: null,
    hydrating: false,
  });
}

const partsOf = (index: number) => useChatStore.getState().messages[index].parts;
const textOf = (index: number) =>
  partsOf(index)
    .filter((part) => part.kind === 'text')
    .map((part) => part.text)
    .join('');

beforeEach(() => {
  reset();
  openChatStream.mockReset();
  fetchConversation.mockReset();
});

afterEach(() => {
  reset();
});

describe('chat-store — send lifecycle', () => {
  it('pushes the user turn, folds text deltas and clears streaming', async () => {
    openChatStream.mockImplementation(
      streamOf([
        { type: 'text-delta', id: 't1', delta: 'Criando ' },
        { type: 'text-delta', id: 't1', delta: 'o widget.' },
        { type: 'finish' },
      ]),
    );

    const promise = useChatStore.getState().send('crie um widget');
    expect(useChatStore.getState().messages[0]).toMatchObject({ role: 'user' });
    await promise;

    const { messages, streaming } = useChatStore.getState();
    expect(streaming).toBe(false);
    expect(messages).toHaveLength(2);
    expect(textOf(0)).toBe('crie um widget');
    expect(messages[1].role).toBe('assistant');
    expect(textOf(1)).toBe('Criando o widget.');
  });

  it('says which notice the person was reading, and asks for it again', async () => {
    openChatStream.mockImplementation(
      (_request: ChatRequest, options?: ChatStreamOptions): AsyncGenerator<AssistantEvent> => {
        options?.onResponse?.(new Response());
        return streamOf([{ type: 'finish' }])();
      },
    );
    const client = new QueryClient();
    useChatStore.getState().bindQueryClient(client);

    await useChatStore.getState().send('before anything is known');
    client.setQueryData(assistantKeys.info(), { readable: false });
    await useChatStore.getState().send('nobody reads');
    expect(client.getQueryState(assistantKeys.info())?.isInvalidated).toBe(true);
    client.setQueryData(assistantKeys.info(), { readable: true });
    await useChatStore.getState().send('somebody may read');

    expect(openChatStream.mock.calls.map(([request]) => (request as ChatRequest).told)).toEqual([
      false,
      false,
      true,
    ]);
  });

  it('ignores an empty message', async () => {
    await useChatStore.getState().send('   ');
    expect(openChatStream).not.toHaveBeenCalled();
    expect(useChatStore.getState().messages).toEqual([]);
  });

  it('sends the page context and conversation id with the turn', async () => {
    openChatStream.mockImplementation(streamOf([{ type: 'finish' }]));
    useChatStore.setState({ conversationId: 'conv-1' });
    useChatStore.getState().setContext({ route: '/dashboards/x', dashboardUlid: 'x' });

    await useChatStore.getState().send('oi');

    expect(openChatStream.mock.calls[0][0]).toMatchObject({
      message: 'oi',
      conversationId: 'conv-1',
      context: { route: '/dashboards/x', dashboardUlid: 'x' },
    });
  });

  it('records the conversation id streamed as a data part', async () => {
    openChatStream.mockImplementation(
      streamOf([{ type: 'conversation', conversationId: 'conv-9' }, { type: 'finish' }]),
    );
    await useChatStore.getState().send('oi');
    expect(useChatStore.getState().conversationId).toBe('conv-9');
  });

  it('drops an assistant turn that produced no parts at all', async () => {
    openChatStream.mockImplementation(streamOf([{ type: 'finish' }]));
    await useChatStore.getState().send('oi');
    expect(useChatStore.getState().messages).toHaveLength(1);
  });
});

describe('chat-store — tool parts', () => {
  it('tracks a tool call from running to done', async () => {
    openChatStream.mockImplementation(
      streamOf([
        { type: 'tool-call-start', toolCallId: 'c1', toolName: 'create_widget' },
        {
          type: 'tool-input',
          toolCallId: 'c1',
          toolName: 'create_widget',
          input: { name: 'Vendas' },
        },
        {
          type: 'tool-result',
          toolCallId: 'c1',
          toolName: 'create_widget',
          output: { ulid: ULID },
          isError: false,
        },
        { type: 'finish' },
      ]),
    );

    await useChatStore.getState().send('crie');
    const tool = partsOf(1)[0] as ToolPart;
    expect(tool).toMatchObject({
      kind: 'tool',
      id: 'c1',
      toolName: 'create_widget',
      status: 'done',
      input: { name: 'Vendas' },
      output: { ulid: ULID },
    });
  });

  it('marks an errored tool result without invalidating caches', async () => {
    const client = new QueryClient();
    const invalidateQueries = vi.spyOn(client, 'invalidateQueries');
    useChatStore.getState().bindQueryClient(client);
    openChatStream.mockImplementation(
      streamOf([
        { type: 'tool-call-start', toolCallId: 'c1', toolName: 'create_widget' },
        {
          type: 'tool-result',
          toolCallId: 'c1',
          toolName: 'create_widget',
          output: { code: 'validation.failed' },
          isError: true,
        },
      ]),
    );

    await useChatStore.getState().send('crie');
    expect((partsOf(1)[0] as ToolPart).status).toBe('error');
    expect(invalidateQueries).not.toHaveBeenCalled();
  });

  it('fans a successful tool result out to the query cache', async () => {
    const client = new QueryClient();
    const invalidateQueries = vi.spyOn(client, 'invalidateQueries');
    useChatStore.getState().bindQueryClient(client);
    openChatStream.mockImplementation(
      streamOf([
        { type: 'tool-call-start', toolCallId: 'c1', toolName: 'create_widget' },
        {
          type: 'tool-result',
          toolCallId: 'c1',
          toolName: 'create_widget',
          output: { ulid: ULID },
          isError: false,
        },
      ]),
    );

    await useChatStore.getState().send('crie');
    const keys = invalidateQueries.mock.calls.map(([arg]) => arg?.queryKey);
    expect(keys).toContainEqual(['widgets', 'list']);
    expect(keys).toContainEqual(['widgets', ULID, 'render']);
  });

  it('marks a denied tool call', async () => {
    openChatStream.mockImplementation(
      streamOf([
        { type: 'tool-call-start', toolCallId: 'c1', toolName: 'delete_widget' },
        { type: 'tool-denied', toolCallId: 'c1', toolName: 'delete_widget' },
      ]),
    );
    await useChatStore.getState().send('apague');
    expect((partsOf(1)[0] as ToolPart).status).toBe('denied');
  });
});

describe('chat-store — approvals', () => {
  it('queues an approval request and resumes the turn with the decision', async () => {
    openChatStream.mockImplementationOnce(
      streamOf([
        { type: 'tool-call-start', toolCallId: 'c1', toolName: 'delete_widget' },
        {
          type: 'approval-request',
          approvalId: 'ap-1',
          toolCallId: 'c1',
          toolName: 'delete_widget',
          args: { ulid: ULID },
          subject: 'Vendas',
        },
      ]),
    );

    await useChatStore.getState().send('apague o widget');
    expect(useChatStore.getState().pendingApprovals).toEqual([
      { id: 'ap-1', toolName: 'delete_widget', args: { ulid: ULID }, subject: 'Vendas' },
    ]);

    openChatStream.mockImplementationOnce(
      streamOf([
        {
          type: 'tool-result',
          toolCallId: 'c1',
          toolName: 'delete_widget',
          output: { deleted: true },
          isError: false,
        },
        { type: 'finish' },
      ]),
    );

    await useChatStore.getState().decide({ 'ap-1': true });

    expect(openChatStream.mock.calls[1][0]).toMatchObject({ decisions: { 'ap-1': true } });
    expect(useChatStore.getState().pendingApprovals).toEqual([]);
  });

  it('drops the cards when the person writes instead of deciding', async () => {
    useChatStore.setState({
      pendingApprovals: [{ id: 'ap-1', toolName: 'delete_widget', args: {} }],
    });
    openChatStream.mockImplementationOnce(streamOf([{ type: 'finish' }]));
    await useChatStore.getState().send('deixa pra lá');
    expect(useChatStore.getState().pendingApprovals).toEqual([]);
  });

  it('never queues the same approval twice', async () => {
    const approval: AssistantEvent = {
      type: 'approval-request',
      approvalId: 'ap-1',
      toolCallId: 'c1',
      toolName: 'delete_dataset',
      args: {},
    };
    openChatStream.mockImplementation(streamOf([approval, approval]));
    await useChatStore.getState().send('apague');
    expect(useChatStore.getState().pendingApprovals).toHaveLength(1);
  });
});

describe('chat-store — abort, errors and reset', () => {
  it('aborts the stream and keeps the partial answer', async () => {
    openChatStream.mockImplementation((_request: ChatRequest, options?: ChatStreamOptions) =>
      (async function* () {
        yield { type: 'text-delta', id: 't1', delta: 'parcial' } as AssistantEvent;
        await Promise.resolve();
        if (options?.signal?.aborted) throw new DOMException('aborted', 'AbortError');
        yield { type: 'text-delta', id: 't1', delta: ' resto' } as AssistantEvent;
      })(),
    );

    const promise = useChatStore.getState().send('oi');
    await Promise.resolve();
    useChatStore.getState().abort();
    await promise;

    const state = useChatStore.getState();
    expect(state.streaming).toBe(false);
    expect(state.error).toBeNull();
    expect(textOf(1)).toBe('parcial');
  });

  it('surfaces a pre-stream ApiError as an error code', async () => {
    // The transport rejects on the FIRST next(): the JSON error envelope
    // arrives before any SSE frame does.
    openChatStream.mockImplementation(() => ({
      [Symbol.asyncIterator]: () => ({
        next: () => Promise.reject(new ApiError(422, 'ai.key_required', 'no key')),
      }),
    }));

    await useChatStore.getState().send('oi');
    const state = useChatStore.getState();
    expect(state.error).toEqual({ code: 'ai.key_required', message: 'no key' });
    expect(state.streaming).toBe(false);
    // Only the user turn survives — the empty assistant bubble is dropped.
    expect(state.messages).toHaveLength(1);
  });

  it('maps a mid-stream error part onto ai.stream_failed', async () => {
    openChatStream.mockImplementation(
      streamOf([
        { type: 'text-delta', id: 't1', delta: 'oi' },
        { type: 'error', message: 'provider exploded' },
      ]),
    );
    await useChatStore.getState().send('oi');
    expect(useChatStore.getState().error).toEqual({
      code: 'ai.stream_failed',
      message: 'provider exploded',
    });
  });

  it('refuses to start a second turn while one is streaming', async () => {
    openChatStream.mockImplementation(streamOf([{ type: 'finish' }]));
    const first = useChatStore.getState().send('um');
    await useChatStore.getState().send('dois');
    await first;
    expect(openChatStream).toHaveBeenCalledTimes(1);
  });

  it('newConversation wipes the transcript and the thread id', async () => {
    openChatStream.mockImplementation(
      streamOf([
        { type: 'conversation', conversationId: 'conv-1' },
        { type: 'text-delta', id: 't', delta: 'x' },
      ]),
    );
    await useChatStore.getState().send('oi');

    useChatStore.getState().newConversation();
    const state = useChatStore.getState();
    expect(state.messages).toEqual([]);
    expect(state.conversationId).toBeNull();
    expect(state.pendingApprovals).toEqual([]);
    expect(state.streaming).toBe(false);
  });
});

describe('chat-store — page context', () => {
  it('keeps the focused widget across a same-route context refresh', () => {
    const store = useChatStore.getState();
    store.setContext({ route: '/dashboards/D1', dashboardUlid: 'D1' });
    store.setWidgetUlid('W1');
    // The dock re-pushes the route on mount — it must not wipe the widget the
    // cell button just set.
    store.setContext({ route: '/dashboards/D1', dashboardUlid: 'D1' });

    expect(useChatStore.getState().context).toEqual({
      route: '/dashboards/D1',
      dashboardUlid: 'D1',
      widgetUlid: 'W1',
    });
  });

  it('drops the focused widget when the user navigates away', () => {
    const store = useChatStore.getState();
    store.setContext({ route: '/dashboards/D1', dashboardUlid: 'D1' });
    store.setWidgetUlid('W1');
    store.setContext({ route: '/models/M1', datasetUlid: 'M1' });

    expect(useChatStore.getState().context?.widgetUlid).toBeUndefined();
  });

  it('clears the focused widget on demand', () => {
    const store = useChatStore.getState();
    store.setContext({ route: '/dashboards/D1', dashboardUlid: 'D1' });
    store.setWidgetUlid('W1');
    store.setWidgetUlid(null);

    expect(useChatStore.getState().context?.widgetUlid).toBeUndefined();
  });

  it('sends the widget ulid with the turn', async () => {
    openChatStream.mockImplementation(streamOf([{ type: 'finish' }]));
    useChatStore.getState().setContext({ route: '/dashboards/D1', dashboardUlid: 'D1' });
    useChatStore.getState().setWidgetUlid('W1');

    await useChatStore.getState().send('sobre este widget');

    expect(openChatStream.mock.calls[0][0].context).toMatchObject({ widgetUlid: 'W1' });
  });
});

describe('chat-store — prefill', () => {
  it('holds the text until the composer drains it', () => {
    useChatStore.getState().prefill('Sobre o widget "Vendas": ');
    expect(useChatStore.getState().prefillText).toBe('Sobre o widget "Vendas": ');

    useChatStore.getState().consumePrefill();
    expect(useChatStore.getState().prefillText).toBeNull();
  });

  it('is dropped by a new conversation', () => {
    useChatStore.getState().prefill('x');
    useChatStore.getState().newConversation();
    expect(useChatStore.getState().prefillText).toBeNull();
  });
});

describe('chat-store — retry', () => {
  it('re-sends the last user message without duplicating the user bubble', async () => {
    openChatStream.mockImplementation(streamOf([{ type: 'error', message: 'boom' }]));
    await useChatStore.getState().send('crie um widget');
    expect(useChatStore.getState().lastUserMessage).toBe('crie um widget');

    openChatStream.mockImplementation(streamOf([{ type: 'text-delta', id: 't', delta: 'ok' }]));
    await useChatStore.getState().retry();

    expect(openChatStream).toHaveBeenCalledTimes(2);
    expect(openChatStream.mock.calls[1][0].message).toBe('crie um widget');
    expect(useChatStore.getState().error).toBeNull();
    const users = useChatStore.getState().messages.filter((m) => m.role === 'user');
    expect(users).toHaveLength(1);
  });

  it('does nothing when the user never sent anything', async () => {
    await useChatStore.getState().retry();
    expect(openChatStream).not.toHaveBeenCalled();
  });
});

describe('chat-store — resume', () => {
  const DETAIL: ConversationDetail = {
    id: 'conv-9',
    messages: [
      { id: 'm1', role: 'user', content: 'liste as conexões' },
      {
        id: 'm2',
        role: 'assistant',
        content: 'Uma conexão.',
        toolCalls: [{ id: 'call_1', name: 'list_data_sources', arguments: [] }],
        toolResults: [{ id: 'call_1', output: '{"count":1}' }],
      },
    ],
  };

  it('hydrates the transcript and adopts the thread id', async () => {
    fetchConversation.mockResolvedValue(DETAIL);

    await expect(useChatStore.getState().resume('conv-9')).resolves.toBe(true);

    const state = useChatStore.getState();
    expect(state.conversationId).toBe('conv-9');
    expect(state.messages).toHaveLength(2);
    expect(state.messages[1].parts.map((part) => part.kind)).toEqual(['tool', 'text']);
    expect((state.messages[1].parts[0] as ToolPart).toolName).toBe('list_data_sources');
    expect(state.lastUserMessage).toBe('liste as conexões');
    expect(state.hydrating).toBe(false);
  });

  it('brings back what still waits, and decides it as usual', async () => {
    fetchConversation.mockResolvedValue({
      id: 'conv-9',
      messages: [
        { id: 'm1', role: 'user', content: 'publique' },
        {
          id: 'm2',
          role: 'assistant',
          content: '',
          toolCalls: [
            { id: 'c1', name: 'publish_dashboard', arguments: { dashboardUlid: ULID } },
            { id: 'c0', name: 'delete_widget', arguments: {} },
          ],
          toolResults: [],
        },
      ],
      pendingApprovals: [
        {
          id: 'c1',
          name: 'publish_dashboard',
          arguments: { dashboardUlid: ULID },
          subject: 'Vendas',
        },
      ],
    });

    await useChatStore.getState().resume('conv-9');

    const state = useChatStore.getState();
    expect(state.pendingApprovals).toMatchObject([
      {
        id: 'c1',
        toolName: 'publish_dashboard',
        args: { dashboardUlid: ULID },
        subject: 'Vendas',
      },
    ]);
    expect(state.messages[1].parts.map((part) => (part as ToolPart).status)).toEqual([
      'running',
      'denied',
    ]);

    openChatStream.mockImplementationOnce(streamOf([{ type: 'finish' }]));
    await useChatStore.getState().decide({ c1: true });
    expect(openChatStream.mock.calls.at(-1)?.[0]).toMatchObject({
      conversationId: 'conv-9',
      decisions: { c1: true },
    });
    expect(useChatStore.getState().pendingApprovals).toEqual([]);
  });

  it('replaces whatever was on screen (switching threads from the history menu)', async () => {
    openChatStream.mockImplementation(streamOf([{ type: 'finish' }]));
    await useChatStore.getState().send('conversa antiga');
    fetchConversation.mockResolvedValue(DETAIL);

    await useChatStore.getState().resume('conv-9');

    expect(useChatStore.getState().messages).toHaveLength(2);
    expect(useChatStore.getState().messages[0].id.startsWith('h:')).toBe(true);
  });

  it('does not bring a thread back over what the person did meanwhile', async () => {
    let answer: (detail: ConversationDetail) => void = () => {};
    const late = () =>
      fetchConversation.mockReturnValueOnce(
        new Promise<ConversationDetail>((resolve) => {
          answer = resolve;
        }),
      );

    late();
    let opening = useChatStore.getState().resume('conv-9');
    useChatStore.getState().newConversation();
    answer(DETAIL);
    await expect(opening).resolves.toBe(false);
    expect(useChatStore.getState()).toMatchObject({
      conversationId: null,
      messages: [],
      hydrating: false,
    });

    late();
    opening = useChatStore.getState().resume('conv-9');
    openChatStream.mockImplementationOnce(streamOf([{ type: 'finish' }]));
    await useChatStore.getState().send('outra coisa');
    answer(DETAIL);
    await expect(opening).resolves.toBe(false);
    expect(useChatStore.getState().lastUserMessage).toBe('outra coisa');
  });

  it('forgets a 404 thread instead of keeping the pointer', async () => {
    useChatStore.setState({ conversationId: 'conv-gone' });
    fetchConversation.mockRejectedValue(new ApiError(404, 'ai.conversation_not_found', 'gone'));

    await expect(useChatStore.getState().resume('conv-gone')).resolves.toBe(false);

    const state = useChatStore.getState();
    expect(state.conversationId).toBeNull();
    expect(state.messages).toEqual([]);
    expect(state.hydrating).toBe(false);
  });

  it('keeps the current thread when the replay fails for another reason', async () => {
    useChatStore.setState({ conversationId: 'conv-1' });
    fetchConversation.mockRejectedValue(new ApiError(500, 'http.unexpected', 'boom'));

    await expect(useChatStore.getState().resume('conv-1')).resolves.toBe(false);
    expect(useChatStore.getState().conversationId).toBe('conv-1');
  });
});
