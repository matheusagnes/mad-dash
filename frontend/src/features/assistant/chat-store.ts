/**
 * Assistant conversation state (zustand).
 *
 * The TRANSCRIPT is client state only and deliberately not persisted: it is
 * server-owned (GET /ai/conversations/{id} replays it) and mirroring it into
 * localStorage would leak connector details across sessions. What IS persisted
 * is the conversation POINTER — in sessionStorage, exactly like the auth token
 * (see `conversation-storage.ts`) — so a reload inside the tab resumes the
 * same thread instead of silently starting a new one.
 *
 * The store owns the streaming lifecycle: it opens the SSE turn, folds the
 * protocol events into the message list, collects human-approval requests, and
 * fans tool results out to the query cache (invalidation.ts / editor-sync.ts).
 */
import type { QueryClient } from '@tanstack/react-query';
import { create } from 'zustand';
import { assertSession, onSessionReset, sessionRevision } from '@/lib/session-lifecycle';
import { useUiStore } from '@/app/ui-store';
import { ApiError } from '@/lib/http';
import {
  CONVERSATION_HEADER,
  assistantApi,
  openChatStream,
  type AssistantInfo,
  type ChatContext,
  type ChatDecisions,
  type ChatRequest,
  type Channel,
  type Rating,
} from './api';
import { clearStoredConversationId, storeConversationId } from './conversation-storage';
import { syncDashboardEditor, syncOpenDashboardEditor } from './editor-sync';
import { approvalsFromConversation, lastUserMessageOf, messagesFromConversation } from './history';
import { applyToolInvalidations, isDeletingTool, resourcesOf } from './invalidation';
import type { AssistantEvent } from './protocol';
import { assistantKeys } from './queries';

export type MessageRole = 'user' | 'assistant';

export interface TextPart {
  kind: 'text';
  id: string;
  text: string;
}

export type ToolStatus = 'running' | 'done' | 'error' | 'denied';

export interface ToolPart {
  kind: 'tool';
  id: string;
  toolName: string;
  status: ToolStatus;
  input?: unknown;
  output?: unknown;
}

export type MessagePart = TextPart | ToolPart;

export interface ChatMessage {
  id: string;
  role: MessageRole;
  parts: MessagePart[];
  /** The answer as the server knows it, once it is stored. */
  answerId?: string;
  rating?: Rating | null;
}

export interface PendingApproval {
  /** `approvalId` — the key the backend expects back in `decisions`. */
  id: string;
  toolName: string;
  args: unknown;
  subject?: string;
  /** The target is gone since the call was made: it can only be refused. */
  unavailable?: boolean;
}

export interface ChatError {
  code: string;
  message: string;
}

interface ChatState {
  conversationId: string | null;
  messages: ChatMessage[];
  streaming: boolean;
  pendingApprovals: PendingApproval[];
  error: ChatError | null;
  /** Page context sent with every turn (set by the dock). */
  context: ChatContext | null;
  /** Model override; null = the provider default saved in the BYOK settings. */
  model: string | null;
  /** What a new conversation is about. Null once it began, or when it is about anything. */
  channel: Channel | null;
  /** Last message the user actually sent — re-sent by `retry()`. */
  lastUserMessage: string | null;
  /** Text pushed into the composer from outside (widget "ask the assistant"). */
  prefillText: string | null;
  /** True while a stored/selected thread is being replayed. */
  hydrating: boolean;

  bindQueryClient: (client: QueryClient) => void;
  setContext: (context: ChatContext) => void;
  setWidgetUlid: (widgetUlid: string | null) => void;
  setModel: (model: string | null) => void;
  setChannel: (channel: Channel | null) => void;

  send: (message: string) => Promise<void>;
  /**
   * One-click analysis ("Analisar com IA"): opens the dock, pins the context
   * the prompt is about and SENDS it — no composer round trip.
   */
  sendAuto: (prompt: string, context?: ChatContext) => Promise<void>;
  retry: () => Promise<void>;
  decide: (decisions: ChatDecisions) => Promise<void>;
  /** Replays a stored thread into the transcript. Resolves to false on 404. */
  resume: (conversationId: string) => Promise<boolean>;
  /** Shows the opinion at once, and takes it back when it could not be stored. */
  rate: (messageId: string, rating: Rating | null, remark?: string) => Promise<boolean>;
  prefill: (text: string) => void;
  consumePrefill: () => void;
  newConversation: () => void;
  abort: () => void;
  clearError: () => void;
}

let idSeq = 0;
/** Local ids only — the server has its own message identity. */
function nextId(prefix: string): string {
  idSeq += 1;
  return `${prefix}-${idSeq}`;
}

/** Test seam: resets the id counter so snapshots stay stable. */
export function resetChatIds(): void {
  idSeq = 0;
}

export const useChatStore = create<ChatState>()((set, get) => {
  let queryClient: QueryClient | null = null;
  let controller: AbortController | null = null;
  /** The thread being opened. Writing or opening something else meanwhile leaves it behind. */
  let replay = 0;
  const leaveReplay = (): void => {
    replay += 1;
    set({ hydrating: false });
  };

  /** Mutates one message in place (immutably) by id. */
  const patchMessage = (messageId: string, patch: (message: ChatMessage) => ChatMessage): void => {
    set((state) => ({
      messages: state.messages.map((message) =>
        message.id === messageId ? patch(message) : message,
      ),
    }));
  };

  /**
   * Finds an existing tool part by call id across ALL messages, newest first.
   * An approval resume streams the tool OUTPUT in a later turn than the tool
   * INPUT (the paused call lives in the previous assistant message), so
   * attribution cannot be scoped to the current turn's message.
   */
  const findToolPart = (toolCallId: string): { messageId: string; part: ToolPart } | null => {
    const { messages } = get();
    for (let i = messages.length - 1; i >= 0; i -= 1) {
      const part = messages[i].parts.find(
        (candidate): candidate is ToolPart =>
          candidate.kind === 'tool' && candidate.id === toolCallId,
      );
      if (part !== undefined) return { messageId: messages[i].id, part };
    }
    return null;
  };

  const upsertToolPart = (
    messageId: string,
    toolCallId: string,
    patch: Partial<Omit<ToolPart, 'kind' | 'id'>>,
  ): void => {
    // Never let the parser's 'unknown' fallback overwrite a resolved name.
    const safePatch = patch.toolName === 'unknown' ? { ...patch, toolName: undefined } : patch;
    const existing = findToolPart(toolCallId);
    if (existing !== null) {
      patchMessage(existing.messageId, (message) => {
        const parts = message.parts.slice();
        const index = parts.findIndex((part) => part.kind === 'tool' && part.id === toolCallId);
        parts[index] = { ...(parts[index] as ToolPart), ...safePatch };
        return { ...message, parts };
      });
      return;
    }
    patchMessage(messageId, (message) => {
      const created: ToolPart = {
        kind: 'tool',
        id: toolCallId,
        toolName: patch.toolName ?? 'unknown',
        status: patch.status ?? 'running',
        input: patch.input,
        output: patch.output,
      };
      return { ...message, parts: [...message.parts, created] };
    });
  };

  const appendText = (messageId: string, textId: string, delta: string): void => {
    patchMessage(messageId, (message) => {
      const index = message.parts.findIndex((part) => part.kind === 'text' && part.id === textId);
      if (index === -1) {
        return { ...message, parts: [...message.parts, { kind: 'text', id: textId, text: delta }] };
      }
      const parts = message.parts.slice();
      const current = parts[index] as TextPart;
      parts[index] = { ...current, text: current.text + delta };
      return { ...message, parts };
    });
  };

  /** Fans a completed tool call out to the caches the studio reads from. */
  const propagate = (event: Extract<AssistantEvent, { type: 'tool-result' }>): void => {
    if (queryClient === null) return;
    const { ulid } = applyToolInvalidations(queryClient, event.toolName, event.output, event.input);
    const resources = resourcesOf(event.toolName);
    if (resources.includes('dashboard')) {
      syncDashboardEditor(queryClient, ulid);
    } else if (resources.includes('widget') && isDeletingTool(event.toolName)) {
      // A widget deletion prunes layout items from drafts the tool payload
      // never names — reconcile whichever editor is open (see editor-sync).
      syncOpenDashboardEditor(queryClient);
    }
  };

  const applyEvent = (messageId: string, event: AssistantEvent): void => {
    switch (event.type) {
      case 'text-delta':
        appendText(messageId, event.id, event.delta);
        break;
      case 'tool-call-start':
        upsertToolPart(messageId, event.toolCallId, {
          toolName: event.toolName,
          status: 'running',
        });
        break;
      case 'tool-input':
        upsertToolPart(messageId, event.toolCallId, {
          toolName: event.toolName,
          input: event.input,
        });
        break;
      case 'tool-result': {
        // Approval resumes stream the output without a toolName — recover it
        // from the paused call recorded in an earlier turn so the activity
        // chip resolves and cache invalidation still fires.
        const toolName =
          event.toolName !== 'unknown'
            ? event.toolName
            : (findToolPart(event.toolCallId)?.part.toolName ?? 'unknown');
        upsertToolPart(messageId, event.toolCallId, {
          toolName,
          status: event.isError ? 'error' : 'done',
          output: event.output,
        });
        if (!event.isError) propagate({ ...event, toolName });
        break;
      }
      case 'tool-denied':
        upsertToolPart(messageId, event.toolCallId, {
          toolName: event.toolName,
          status: 'denied',
        });
        break;
      case 'approval-request':
        set((state) =>
          state.pendingApprovals.some((approval) => approval.id === event.approvalId)
            ? state
            : {
                pendingApprovals: [
                  ...state.pendingApprovals,
                  {
                    id: event.approvalId,
                    toolName: event.toolName,
                    args: event.args,
                    subject: event.subject,
                  },
                ],
              },
        );
        break;
      case 'conversation':
        set({ conversationId: event.conversationId });
        storeConversationId(event.conversationId);
        break;
      case 'error':
        set({ error: { code: 'ai.stream_failed', message: event.message } });
        break;
      case 'finish':
        if (event.messageId !== undefined) {
          const answerId = event.messageId;
          patchMessage(messageId, (message) => ({ ...message, answerId }));
        }
        break;
    }
  };

  /** One streamed turn — shared by `send` (message) and `decide` (decisions). */
  const runTurn = async (payload: Pick<ChatRequest, 'message' | 'decisions'>): Promise<void> => {
    if (get().streaming) return;

    const revision = sessionRevision();
    const assistantId = nextId('a');
    controller = new AbortController();
    set((state) => ({
      streaming: true,
      error: null,
      messages: [...state.messages, { id: assistantId, role: 'assistant', parts: [] }],
    }));

    const { conversationId, context, model, channel } = get();

    try {
      const stream = openChatStream(
        {
          ...payload,
          conversationId: conversationId ?? undefined,
          channel: conversationId === null ? (channel ?? undefined) : undefined,
          context: context ?? undefined,
          model: model ?? undefined,
          told: queryClient?.getQueryData<AssistantInfo>(assistantKeys.info())?.readable === true,
        },
        {
          signal: controller.signal,
          onResponse: (response) => {
            if (sessionRevision() !== revision) return;
            // Who reads may have changed since the page was opened.
            void queryClient?.invalidateQueries({ queryKey: assistantKeys.info() });
            // Preferred handshake: the backend stamps the conversation on the
            // response so a brand-new chat keeps its thread on the next turn.
            const id = response.headers.get(CONVERSATION_HEADER);
            if (id) {
              set({ conversationId: id });
              storeConversationId(id);
            }
          },
        },
      );
      for await (const event of stream) {
        assertSession(revision);
        applyEvent(assistantId, event);
      }
    } catch (error) {
      if (sessionRevision() !== revision) return;
      if (error instanceof DOMException && error.name === 'AbortError') {
        // User pressed Esc — the partial answer stays on screen.
      } else if (error instanceof ApiError) {
        set({ error: { code: error.code, message: error.message } });
      } else {
        set({
          error: {
            code: 'http.unexpected',
            message: error instanceof Error ? error.message : 'stream failed',
          },
        });
      }
    } finally {
      if (sessionRevision() === revision) {
        controller = null;
        set({ streaming: false });
        // An assistant turn that produced nothing (immediate error) would leave
        // an empty bubble behind.
        set((state) => ({
          messages: state.messages.filter(
            (message) => message.id !== assistantId || message.parts.length > 0,
          ),
        }));
      }
    }
  };

  return {
    conversationId: null,
    messages: [],
    streaming: false,
    pendingApprovals: [],
    error: null,
    context: null,
    model: null,
    channel: null,
    lastUserMessage: null,
    prefillText: null,
    hydrating: false,

    bindQueryClient: (client) => {
      queryClient = client;
    },
    /**
     * Route-driven context. `widgetUlid` is NOT route-derived — it is set by
     * clicking a dashboard cell — so it survives a same-route refresh (the
     * dock re-runs this effect on mount, after the cell already set it) and is
     * only dropped when the user actually navigates elsewhere.
     */
    setContext: (context) => {
      const current = get().context;
      const next: ChatContext =
        current !== null && current.route === context.route && current.widgetUlid !== undefined
          ? { ...context, widgetUlid: current.widgetUlid }
          : context;

      if (
        current !== null &&
        current.route === next.route &&
        current.dashboardUlid === next.dashboardUlid &&
        current.datasetUlid === next.datasetUlid &&
        current.widgetUlid === next.widgetUlid
      ) {
        return;
      }
      set({ context: next });
    },
    setWidgetUlid: (widgetUlid) => {
      set((state) => {
        const base: ChatContext = state.context ?? {
          // The dock may not be mounted yet (the cell button opens it), so the
          // route is read from the browser and corrected on the dock's own
          // context effect a tick later.
          route: typeof window === 'undefined' ? '' : window.location.pathname,
        };
        return {
          context:
            widgetUlid === null ? { ...base, widgetUlid: undefined } : { ...base, widgetUlid },
        };
      });
    },
    setModel: (model) => set({ model }),
    setChannel: (channel) => set({ channel }),

    send: async (message) => {
      const text = message.trim();
      if (text === '' || get().streaming) return;
      leaveReplay();
      set((state) => ({
        lastUserMessage: text,
        // Writing instead of deciding is a "no": the server drops them too.
        pendingApprovals: [],
        messages: [
          ...state.messages,
          { id: nextId('u'), role: 'user', parts: [{ kind: 'text', id: 'u', text }] },
        ],
      }));
      await runTurn({ message: text });
    },

    /**
     * The auto-insights entry point. Unlike `prefill` (which only seeds the
     * composer) this DISPATCHES the turn, so it is a no-op while a turn is in
     * flight — the callers disable their buttons on `streaming` too, this is
     * the second line of defence against a double click.
     *
     * The context is written directly rather than through `setContext`: that
     * setter merges with the previous route's widget pin, and an analysis is
     * explicitly about the object the button named.
     */
    sendAuto: async (prompt, context) => {
      if (get().streaming) return;
      useUiStore.getState().setAssistantOpen(true);
      if (context !== undefined) set({ context });
      // A queued prefill would land in the composer as draft text right after
      // the analysis was sent, reading like the message failed to go out.
      set({ prefillText: null });
      await get().send(prompt);
    },

    /** Error-banner action: re-send the message the failed turn was about. */
    retry: async () => {
      const { lastUserMessage, streaming } = get();
      if (lastUserMessage === null || streaming) return;
      set({ error: null });
      await runTurn({ message: lastUserMessage });
    },

    resume: async (conversationId) => {
      const revision = sessionRevision();
      replay += 1;
      const own = replay;
      set({ hydrating: true });
      try {
        const detail = await assistantApi.conversation(conversationId);
        assertSession(revision);
        if (own !== replay) return false;
        const messages = messagesFromConversation(detail);
        controller?.abort();
        controller = null;
        set({
          conversationId,
          messages,
          pendingApprovals: approvalsFromConversation(detail),
          error: null,
          streaming: false,
          lastUserMessage: lastUserMessageOf(messages),
        });
        storeConversationId(conversationId);
        return true;
      } catch (error) {
        if (sessionRevision() !== revision || own !== replay) return false;
        // Gone / never ours: forget the pointer instead of retrying forever.
        if (error instanceof ApiError && error.status === 404) {
          clearStoredConversationId();
          if (get().conversationId === conversationId) set({ conversationId: null });
        }
        return false;
      } finally {
        if (sessionRevision() === revision && own === replay) set({ hydrating: false });
      }
    },

    rate: async (messageId, rating, remark) => {
      const { conversationId, messages } = get();
      const message = messages.find((one) => one.id === messageId);
      if (conversationId === null || message?.answerId === undefined) return false;
      const revision = sessionRevision();
      const before = message.rating ?? null;
      patchMessage(messageId, (one) => ({ ...one, rating }));
      try {
        await assistantApi.rate(conversationId, message.answerId, rating, remark);
        return true;
      } catch {
        if (sessionRevision() === revision) {
          patchMessage(messageId, (one) => ({ ...one, rating: before }));
        }
        return false;
      }
    },
    prefill: (text) => set({ prefillText: text }),
    consumePrefill: () => set({ prefillText: null }),

    decide: async (decisions) => {
      if (get().streaming) return;
      const ids = Object.keys(decisions);
      // Resolved approvals leave the queue before the turn resumes so the
      // cards cannot be double-submitted.
      set((state) => ({
        pendingApprovals: state.pendingApprovals.filter((approval) => !ids.includes(approval.id)),
      }));
      await runTurn({ decisions });
    },

    newConversation: () => {
      leaveReplay();
      controller?.abort();
      controller = null;
      clearStoredConversationId();
      set({
        conversationId: null,
        channel: null,
        messages: [],
        pendingApprovals: [],
        error: null,
        streaming: false,
        lastUserMessage: null,
        prefillText: null,
      });
    },

    abort: () => {
      controller?.abort();
      controller = null;
    },

    clearError: () => set({ error: null }),
  };
});

onSessionReset(() => {
  useChatStore.getState().abort();
  useChatStore.setState(useChatStore.getInitialState(), true);
});
