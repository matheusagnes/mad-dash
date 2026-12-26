/**
 * Assistant transport.
 *
 * Two very different shapes live here:
 * - the REST endpoints (BYOK keys, model catalog, conversation history) go
 *   through `lib/http.ts` like every other feature — envelope unwrapping and
 *   ApiError mapping for free;
 * - the chat endpoint streams SSE, which `fetch`-wrapper `http()` cannot
 *   express (it always awaits `response.json()`), so it uses raw `fetch` and
 *   MIRRORS http.ts's conventions by hand: same base URL, same Bearer header,
 *   same `{error:{code,message,details}}` → ApiError mapping, same 401/419
 *   auth funnel.
 */
import '@/features/auth/session-store';
import { isAuthStatus, notifyAuthError } from '@/lib/auth-error';
import { ApiError, api, http, studioHeaders } from '@/lib/http';
import { parseAssistantStream, type AssistantEvent } from './protocol';
import { readSseFrames } from './sse';
import { assertSession, sessionRevision, sessionSignal } from '@/lib/session-lifecycle';

const baseUrl = import.meta.env.VITE_API_URL ?? '';

export const LLM_PROVIDERS = ['openrouter', 'minimax'] as const;
export type LlmProvider = (typeof LLM_PROVIDERS)[number];

/** Masked BYOK entry — the key itself is write-only and never comes back. */
export interface LlmKeySummary {
  provider: LlmProvider;
  hasKey: boolean;
  keySuffix: string;
  defaultModel: string | null;
}

export interface LlmModelOption {
  id: string;
  label: string;
  context?: number;
}

export interface LlmKeyPayload {
  key?: string;
  defaultModel?: string | null;
}

/**
 * The ORGANIZATION's key summary — the twin of {@see LlmKeySummary}, plus when
 * it was last touched. Admin-only: it funds what the organization serves to
 * other people (the embedded assistant, the scheduled AI digests), while the
 * personal key above only funds the studio chat of whoever typed it.
 */
export interface OrgLlmKeySummary extends LlmKeySummary {
  updatedAt: string | null;
}

/** This month's AI spend, as reported by `meta.usage` of GET /ai/org-keys. */
export interface OrgAiUsage {
  /** YYYY-MM, in the server's clock. */
  period: string;
  /** `remaining === -1` means the install runs the assistant uncapped. */
  embedAssistant: { used: number; limit: number; remaining: number };
  digest: { used: number };
}

/** GET /ai/org-keys, envelope kept whole — the usage line lives in `meta`. */
export interface OrgLlmKeysResult {
  keys: OrgLlmKeySummary[];
  usage: OrgAiUsage | null;
  embedAssistantEnabled: boolean;
}

export interface ConversationSummary {
  id: string;
  title: string;
  updatedAt: string;
}

/** One replayed tool call — the chip label comes from `name`. */
export interface ConversationToolCall {
  id: string;
  name: string;
  arguments?: unknown;
}

/** Its result, matched to the call by id. `output` is the tool's raw return. */
export interface ConversationToolResult {
  id: string;
  output?: unknown;
}

export interface ConversationMessage {
  id?: string;
  role: 'user' | 'assistant' | 'system' | 'tool';
  content: string;
  toolCalls?: ConversationToolCall[];
  toolResults?: ConversationToolResult[];
  createdAt?: string | null;
  [extra: string]: unknown;
}

/** A call that still waits for the person, with the name that its target has now. */
export interface ConversationApproval extends ConversationToolCall {
  subject?: string;
  /** The target is gone, or out of reach: the call can only be refused. */
  unavailable?: boolean;
}

export interface ConversationDetail {
  id: string;
  title?: string;
  updatedAt?: string | null;
  messages: ConversationMessage[];
  /** Absent when nothing waits. */
  pendingApprovals?: ConversationApproval[];
}

export const assistantApi = {
  llmKeys: () => api.get<LlmKeySummary[]>('/api/v1/me/llm-keys'),
  saveLlmKey: (provider: LlmProvider, payload: LlmKeyPayload) =>
    api.put<LlmKeySummary>(`/api/v1/me/llm-keys/${provider}`, payload),
  removeLlmKey: (provider: LlmProvider) => api.delete<void>(`/api/v1/me/llm-keys/${provider}`),
  models: (provider: LlmProvider) =>
    api.get<LlmModelOption[]>(`/api/v1/me/llm-keys/${provider}/models`),
  /**
   * Organization key (admin only — a member gets 403 `auth.forbidden`). The
   * envelope is kept whole because `meta` carries the month's usage, which is
   * half of what the screen has to answer.
   */
  orgLlmKeys: async (): Promise<OrgLlmKeysResult> => {
    const envelope = await http<OrgLlmKeySummary[]>('/api/v1/ai/org-keys', { method: 'GET' });
    const meta = (envelope.meta ?? {}) as {
      usage?: OrgAiUsage;
      embedAssistantEnabled?: boolean;
    };
    return {
      keys: envelope.data,
      usage: meta.usage ?? null,
      embedAssistantEnabled: meta.embedAssistantEnabled !== false,
    };
  },

  /** Write-only, like the personal key: the response echoes summaries only. */
  saveOrgLlmKey: (provider: LlmProvider, payload: LlmKeyPayload) =>
    api.put<OrgLlmKeySummary[]>(`/api/v1/ai/org-keys/${provider}`, payload),

  removeOrgLlmKey: (provider: LlmProvider) => api.delete<void>(`/api/v1/ai/org-keys/${provider}`),

  conversations: () => api.get<ConversationSummary[]>('/api/v1/ai/conversations'),
  conversation: (id: string) => api.get<ConversationDetail>(`/api/v1/ai/conversations/${id}`),
};

/** Page the user is looking at — prefixed to the prompt server-side. */
export interface ChatContext {
  route: string;
  dashboardUlid?: string;
  datasetUlid?: string;
  /** Set by "Perguntar ao assistente" on a dashboard cell, not by the route. */
  widgetUlid?: string;
}

/** Approval verdicts keyed by `approvalId` (see protocol.ts). */
export type ChatDecisions = Record<string, boolean | { approved: boolean; reason?: string }>;

export interface ChatRequest {
  message?: string;
  decisions?: ChatDecisions;
  conversationId?: string | null;
  context?: ChatContext;
  model?: string | null;
}

export interface ChatStreamOptions {
  signal?: AbortSignal;
  /** Called once with the raw Response, before the body is consumed. */
  onResponse?: (response: Response) => void;
}

/** Header the backend may use to hand back the (possibly new) conversation. */
export const CONVERSATION_HEADER = 'x-conversation-id';

/**
 * Same authentication and tab-scoped organization as JSON/download requests.
 */
function chatHeaders(): Record<string, string> {
  return {
    Accept: 'text/event-stream',
    'Content-Type': 'application/json',
    ...studioHeaders(),
  };
}

/** Turns a non-2xx (or non-SSE) chat response into the shared ApiError. */
async function errorFromResponse(response: Response, revision: number): Promise<ApiError> {
  let body: unknown = null;
  try {
    body = await response.json();
  } catch {
    // Non-JSON body (proxy/HTML error page) — status carries the meaning.
  }
  const envelope = (
    body as {
      error?: { code?: string; message?: string; details?: Record<string, unknown> };
    } | null
  )?.error;
  const error = new ApiError(
    response.status,
    envelope?.code ?? 'http.unexpected',
    envelope?.message ?? `HTTP ${response.status}`,
    envelope?.details,
  );
  assertSession(revision);
  if (isAuthStatus(response.status)) {
    notifyAuthError({ status: error.status, code: error.code });
  }
  return error;
}

/**
 * POSTs a chat turn and yields the parsed protocol events.
 *
 * Errors raised BEFORE the stream starts (422 `ai.key_required`, 403, 429…)
 * arrive as a normal JSON envelope and are thrown as ApiError on the first
 * `next()`. Errors mid-stream arrive as protocol `error` events instead.
 */
export async function* openChatStream(
  request: ChatRequest,
  options: ChatStreamOptions = {},
): AsyncGenerator<AssistantEvent, void, undefined> {
  const revision = sessionRevision();
  let response: Response;
  try {
    response = await fetch(`${baseUrl}/api/v1/ai/chat`, {
      method: 'POST',
      headers: chatHeaders(),
      body: JSON.stringify(request),
      signal: options.signal ? AbortSignal.any([options.signal, sessionSignal()]) : sessionSignal(),
    });
  } catch (error) {
    assertSession(revision);
    // AbortError must stay an abort — only real network faults are remapped.
    if (error instanceof DOMException && error.name === 'AbortError') throw error;
    throw new ApiError(0, 'http.network', 'Network request failed');
  }

  assertSession(revision);
  options.onResponse?.(response);

  if (!response.ok) throw await errorFromResponse(response, revision);
  if (response.body === null) throw new ApiError(0, 'http.unexpected', 'Empty stream body');

  for await (const event of parseAssistantStream(readSseFrames(response.body))) {
    assertSession(revision);
    yield event;
  }
}
