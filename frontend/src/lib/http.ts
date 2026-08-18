/**
 * Fetch wrapper for the mad-dash API.
 *
 * - Base URL from VITE_API_URL (empty in dev: same-origin + Vite proxy).
 * - JSON in/out; Bearer token injected via a getter wired by the session
 *   store (setTokenGetter) — the token itself never lives in this module.
 * - Every non-2xx response throws a typed ApiError parsed from the single
 *   backend envelope `{error: {code, message, details}}`; `code` is a stable
 *   dot-namespaced identifier that doubles as the i18n key (errors:<code>).
 * - 401/419 additionally fan out through the auth-error funnel.
 */
import { isAuthStatus, notifyAuthError } from './auth-error';

export interface ApiErrorBody {
  code: string;
  message: string;
  details?: Record<string, unknown>;
}

export class ApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly details?: Record<string, unknown>;

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

export interface Envelope<T> {
  data: T;
  meta?: Record<string, unknown>;
}

type TokenGetter = () => string | null;

let getToken: TokenGetter = () => null;

/** Wired once by the session store; keeps http.ts free of store imports. */
export function setTokenGetter(getter: TokenGetter): void {
  getToken = getter;
}

const baseUrl = import.meta.env.VITE_API_URL ?? '';

/**
 * Absolute URL for an API path — for browser NAVIGATIONS that cannot go
 * through fetch (the OIDC redirect leg has to be a real page load so the
 * identity provider can take the tab over).
 */
export function apiUrl(path: string): string {
  return `${baseUrl}${path}`;
}

export interface HttpOptions extends Omit<RequestInit, 'body' | 'headers'> {
  body?: unknown;
  headers?: Record<string, string>;
}

export async function http<T>(path: string, options: HttpOptions = {}): Promise<Envelope<T>> {
  const { body, headers, ...rest } = options;
  const token = getToken();
  // A FormData body (file uploads) is passed through untouched: the browser
  // must set Content-Type itself so the multipart boundary matches.
  const isForm = typeof FormData !== 'undefined' && body instanceof FormData;

  let response: Response;
  try {
    response = await fetch(`${baseUrl}${path}`, {
      ...rest,
      headers: {
        Accept: 'application/json',
        ...(body !== undefined && !isForm ? { 'Content-Type': 'application/json' } : {}),
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...headers,
      },
      body: body === undefined ? undefined : isForm ? body : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'http.network', 'Network request failed');
  }

  if (response.status === 204) {
    return { data: undefined as T };
  }

  let json: unknown = null;
  try {
    json = await response.json();
  } catch {
    // Non-JSON body (proxy error page, etc.) — handled below via status.
  }

  if (!response.ok) {
    const errorBody = (json as { error?: Partial<ApiErrorBody> } | null)?.error;
    const error = new ApiError(
      response.status,
      errorBody?.code ?? 'http.unexpected',
      errorBody?.message ?? `HTTP ${response.status}`,
      errorBody?.details,
    );
    if (isAuthStatus(response.status)) {
      notifyAuthError({ status: error.status, code: error.code });
    }
    throw error;
  }

  return json as Envelope<T>;
}

/**
 * Binary GET, for the few endpoints that answer with a file rather than an
 * envelope (the models-as-code archive). Errors still travel as JSON, so a
 * non-2xx response is parsed and thrown as the same ApiError every other call
 * produces — a download that failed must not save an error page to disk.
 */
export async function getBlob(path: string): Promise<Blob> {
  const token = getToken();

  let response: Response;
  try {
    response = await fetch(`${baseUrl}${path}`, {
      method: 'GET',
      headers: {
        Accept: 'application/octet-stream, application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
    });
  } catch {
    throw new ApiError(0, 'http.network', 'Network request failed');
  }

  if (!response.ok) {
    let body: unknown = null;
    try {
      body = await response.json();
    } catch {
      // Non-JSON error body — the status below is all we have.
    }
    const errorBody = (body as { error?: Partial<ApiErrorBody> } | null)?.error;
    const error = new ApiError(
      response.status,
      errorBody?.code ?? 'http.unexpected',
      errorBody?.message ?? `HTTP ${response.status}`,
      errorBody?.details,
    );
    if (isAuthStatus(response.status)) {
      notifyAuthError({ status: error.status, code: error.code });
    }
    throw error;
  }

  return response.blob();
}

/** Convenience verbs returning the unwrapped `data` member. */
export const api = {
  get: <T>(path: string, options?: HttpOptions) =>
    http<T>(path, { ...options, method: 'GET' }).then((envelope) => envelope.data),
  post: <T>(path: string, body?: unknown, options?: HttpOptions) =>
    http<T>(path, { ...options, method: 'POST', body }).then((envelope) => envelope.data),
  put: <T>(path: string, body?: unknown, options?: HttpOptions) =>
    http<T>(path, { ...options, method: 'PUT', body }).then((envelope) => envelope.data),
  patch: <T>(path: string, body?: unknown, options?: HttpOptions) =>
    http<T>(path, { ...options, method: 'PATCH', body }).then((envelope) => envelope.data),
  delete: <T>(path: string, options?: HttpOptions) =>
    http<T>(path, { ...options, method: 'DELETE' }).then((envelope) => envelope.data),
};
