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
import type { AssistantFace } from '@/shared/look';
import { assertSession, sessionRevision, sessionSignal } from '@/lib/session-lifecycle';

const baseUrl = import.meta.env.VITE_API_URL ?? '';

export const LLM_PROVIDERS = [
  'openrouter',
  'anthropic',
  'openai',
  'gemini',
  'azure',
  'bedrock',
  'minimax',
  'compatible',
] as const;
export type LlmProvider = (typeof LLM_PROVIDERS)[number];

/** An account at a provider. The key itself is write-only and never comes back. */
export interface LlmAccount {
  provider: LlmProvider;
  hasKey: boolean;
  keySuffix: string;
  defaultModel: string | null;
  /** Does the simple work, or null for the default one to do it all. */
  smallModel: string | null;
  /** The address or the region, where the provider asks for one. */
  place: string;
  updatedAt: string | null;
  asks: '' | 'address' | 'region';
  /** The server may work without a key. */
  keyless: boolean;
  /** False when the name of the model has to be typed. */
  listsModels: boolean;
  /** It can be asked. */
  ready: boolean;
  inUse: boolean;
}

export interface LlmModelOption {
  id: string;
  label: string;
  context?: number;
}

export interface LlmAccountChange {
  key?: string;
  defaultModel?: string | null;
  smallModel?: string | null;
  place?: string;
  use?: boolean;
}

/** What a model did with a small question. */
export interface LlmTrial {
  model: string;
  answers: boolean;
  /** Without tools a model only writes: it cannot look at the data. */
  tools: boolean;
  problem?: string;
}

/** Whose accounts: of whoever is signed in, or of the organization (administrators). */
export type AccountOwner = 'person' | 'organization';

const ACCOUNTS: Record<AccountOwner, string> = {
  person: '/api/v1/me/llm-keys',
  organization: '/api/v1/ai/org-keys',
};

export interface AssistantLimit {
  whose: 'person' | 'origin' | 'installation';
  used: number;
  limit: number;
  remaining: number;
}

/** What whoever may ask has to know before. */
export interface AssistantInfo extends AssistantFace {
  /** Administrators may read what is written from now on. */
  readable: boolean;
  /** This person asks with the account of the organization, which has limits. */
  sharedKey: boolean;
  quota: AssistantLimit | null;
  /** YYYY-MM */
  period: string;
}

export const LIMITED = ['person', 'studio', 'embed', 'link', 'digest'] as const;
export type AssistantLimits = Partial<Record<(typeof LIMITED)[number], number | null>>;

export interface AssistantSettings {
  name: string;
  icon: string | null;
  face: AssistantFace;
  instructions: string;
  visitorInstructions: string;
  sharesKey: boolean;
  /** The assistant only uses models that an administrator verified. */
  onlyVerified: boolean;
  readable: boolean;
  readableSince: string | null;
  limits: AssistantLimits;
}

export type AssistantSettingsPatch = Partial<
  Omit<AssistantSettings, 'face' | 'readableSince'>
>;

export interface AssistantSettingsResult {
  settings: AssistantSettings;
  maxInstructions: number;
  maxVisitorInstructions: number;
  /** For embeds and links together, or 0 for none. */
  installationMonthly: number;
  /** False when the installation keeps the assistant away from visitors. */
  visitorsMayAsk: boolean;
}

export interface AssistantSpent {
  questions: number;
  inputTokens: number;
  outputTokens: number;
}

export interface AssistantPerson {
  ulid: string;
  name: string;
  email: string;
}

export interface AssistantUsage {
  period: string;
  origins: (AssistantSpent & {
    origin:
      | 'studio_assistant'
      | 'studio_own_account'
      | 'embed_assistant'
      | 'link_assistant'
      | 'digest';
  })[];
  people: (AssistantPerson & AssistantSpent & { good: number; bad: number })[];
}

/** Subjects of marketing that the assistant knows more of. */
export const CHANNELS = ['traffic', 'social', 'email'] as const;
export type Channel = (typeof CHANNELS)[number];

export type Rating = 'up' | 'down';

export interface ReviewFilters {
  person?: string;
  rating?: Rating | '';
}

export interface ReviewSummary {
  id: string;
  /** Empty when it began before people were told that it can be read. */
  title: string;
  updatedAt: string;
  person: AssistantPerson;
}

export interface Review extends ReviewSummary {
  messages: {
    id: string;
    role: 'user' | 'assistant';
    content: string;
    tools: string[];
    rating: Rating | null;
    remark: string | null;
    createdAt: string | null;
  }[];
}

export interface ConversationSummary {
  id: string;
  title: string;
  channel?: Channel;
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
  rating?: Rating | null;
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

function settingsOf({
  data,
  meta,
}: {
  data: AssistantSettings;
  meta?: Record<string, unknown>;
}): AssistantSettingsResult {
  return {
    settings: data,
    maxInstructions: Number(meta?.maxInstructions ?? 4000),
    maxVisitorInstructions: Number(meta?.maxVisitorInstructions ?? 2000),
    installationMonthly: Number(meta?.installationMonthly ?? 0),
    visitorsMayAsk: meta?.visitorsMayAsk !== false,
  };
}

export const assistantApi = {
  accounts: (owner: AccountOwner) => api.get<LlmAccount[]>(ACCOUNTS[owner]),
  saveAccount: (owner: AccountOwner, provider: LlmProvider, change: LlmAccountChange) =>
    api.put<unknown>(`${ACCOUNTS[owner]}/${provider}`, change),
  removeAccount: (owner: AccountOwner, provider: LlmProvider) =>
    api.delete<void>(`${ACCOUNTS[owner]}/${provider}`),
  testAccount: (owner: AccountOwner, provider: LlmProvider) =>
    api.post<LlmTrial[]>(`${ACCOUNTS[owner]}/${provider}/test`),
  models: (provider: LlmProvider) =>
    api.get<LlmModelOption[]>(`/api/v1/me/llm-keys/${provider}/models`),

  info: () => api.get<AssistantInfo>('/api/v1/ai/assistant'),
  settings: async () => settingsOf(await http<AssistantSettings>('/api/v1/ai/settings', { method: 'GET' })),
  updateSettings: async (patch: AssistantSettingsPatch) =>
    settingsOf(
      await http<AssistantSettings>('/api/v1/ai/settings', {
        method: 'PUT',
        body: patch,
      }),
    ),
  usage: (period: string) =>
    api.get<AssistantUsage>(`/api/v1/ai/usage?${new URLSearchParams({ period })}`),
  reviews: async (filters: ReviewFilters, page: number) => {
    const chosen = Object.entries({ ...filters, page: String(page) }).filter(([, value]) => value);
    const { data, meta } = await http<ReviewSummary[]>(
      `/api/v1/ai/reviews?${new URLSearchParams(chosen as [string, string][])}`,
      { method: 'GET' },
    );
    return {
      items: data,
      pages: Math.max(1, Math.ceil(Number(meta?.total ?? 0) / Number(meta?.perPage ?? 1))),
    };
  },
  review: (id: string) => api.get<Review>(`/api/v1/ai/reviews/${id}`),
  rate: (conversation: string, message: string, rating: Rating | null, remark?: string) =>
    api.put<void>(`/api/v1/ai/conversations/${conversation}/messages/${message}/rating`, {
      rating,
      ...(remark ? { remark } : {}),
    }),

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
  /** Of a new conversation, which keeps it. */
  channel?: Channel;
  context?: ChatContext;
  model?: string | null;
  /** The person was reading that administrators may read what they write. */
  told?: boolean;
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
