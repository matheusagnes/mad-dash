// Transport for the embedded assistant — GET {apiBase}/dashboards/{ulid}/assistant?q=…
//
// Deliberately a standalone function instead of a method on EmbedApi: every
// module under src/embed/assistant/ is reachable ONLY through the lazily
// imported panel, and a method on the shared client would pull this file (and
// the panel's types with it) into the embed entry's module graph even for the
// tokens that have the assistant switched off.
//
// The error type is NOT duplicated: EmbedApiError comes from ../api, so one
// `instanceof` check keeps working across the whole entry — including the 401
// the store turns into its 'expired' funnel.
import { EmbedApiError } from '../api';

/**
 * `meta.usage` of the assistant endpoint. A negative/zero `limit` (and
 * `remaining === -1`) means the plan is UNCAPPED — the UI must then say
 * nothing about a monthly allowance rather than render "-1 left".
 */
export interface AssistantUsage {
  used: number;
  limit: number;
  remaining: number;
}

export interface AssistantReply {
  answer: string;
  /** Absent when the backend did not report usage for this call. */
  usage: AssistantUsage | null;
}

export interface AssistantAsk {
  apiBase: string;
  dashboardUlid: string;
  /** Bearer token, read fresh per call (host:token can rotate it mid-session). */
  token: string | null;
  question: string;
  signal?: AbortSignal;
}

function num(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) ? value : null;
}

/** meta.usage → AssistantUsage, or null when the server reported nothing usable. */
function usageOf(meta: unknown): AssistantUsage | null {
  const raw = (meta as { usage?: unknown } | null | undefined)?.usage;
  if (raw === null || typeof raw !== 'object') return null;
  const used = num((raw as Record<string, unknown>).used);
  const limit = num((raw as Record<string, unknown>).limit);
  const remaining = num((raw as Record<string, unknown>).remaining);
  if (used === null || limit === null || remaining === null) return null;
  return { used, limit, remaining };
}

/**
 * One single-turn question about one dashboard. The question travels
 * URL-encoded in `q`; the credential stays in the Authorization header, never
 * in the URL — the same rule the rest of the embed client follows.
 */
export async function askAssistant({
  apiBase,
  dashboardUlid,
  token,
  question,
  signal,
}: AssistantAsk): Promise<AssistantReply> {
  const base = apiBase.replace(/\/+$/, '');
  const url =
    `${base}/dashboards/${encodeURIComponent(dashboardUlid)}/assistant` +
    `?q=${encodeURIComponent(question)}`;

  let response: Response;
  try {
    response = await fetch(url, {
      method: 'GET',
      headers: {
        Accept: 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      signal,
    });
  } catch {
    throw new EmbedApiError(0, 'http.network', 'Network request failed');
  }

  let json: unknown = null;
  try {
    json = await response.json();
  } catch {
    // Non-JSON body (proxy error page, …) — handled below via status.
  }

  if (!response.ok) {
    const err = (json as { error?: { code?: string; message?: string; details?: unknown } } | null)
      ?.error;
    throw new EmbedApiError(
      response.status,
      err?.code ?? 'http.unexpected',
      err?.message ?? `HTTP ${response.status}`,
      err?.details,
    );
  }

  const envelope = json as { data?: { answer?: unknown }; meta?: unknown } | null;
  const answer = envelope?.data?.answer;
  if (typeof answer !== 'string') {
    throw new EmbedApiError(422, 'ai.answer_invalid', 'The assistant returned no answer');
  }
  return { answer, usage: usageOf(envelope?.meta) };
}
