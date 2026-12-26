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
import { assertSession, sessionRevision, sessionSignal } from './session-lifecycle';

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

const REFUSALS: Record<string, string> = {
  customer: 'refused.customers',
  column_hidden: 'refused.permission',
  summarized_twice: 'refused.summarizedTwice',
  row_scope_table_missing: 'refused.closed',
  row_scope_connection_review: 'refused.closed',
  row_scope_invalid_policy: 'refused.closed',
  row_scope_not_copied: 'refused.closed',
  row_scope_sql_base: 'refused.sql',
  row_scope_prepared_query_required: 'refused.sql',
  row_scope_role_missing: 'refused.noRole',
  row_scope_role_writes: 'refused.roleWrites',
  row_scope_hidden_parts: 'refused.hiddenParts',
  row_scope_connection_administration: 'refused.administrators',
  row_scope_connected_accounts: 'refused.connectedAccounts',
  row_scope_acceleration_admin: 'refused.administrators',
  circle: 'refused.circle',
  depth: 'refused.depth',
  personal_folder: 'refused.personalFolder',
  source_missing: 'question.sourceMissing',
  source_broken: 'question.sourceBroken',
  source_cycle: 'question.sourceCycle',
  source_kind: 'question.sourceKind',
  source_columns: 'question.sourceColumns',
  source_depth: 'question.sourceDepth',
  source_private: 'question.sourcePrivate',
  source_hidden: 'question.sourceHidden',
  join_name: 'question.joinName',
  join_types: 'question.joinTypes',
  join_equality: 'question.joinEquality',
  join_twice: 'question.joinTwice',
};

/** The text of an error in the `errors` namespace. Some reasons have their own. */
export function errorKey(error: ApiError): string {
  const reason = error.details?.reason;
  if (error.details?.requiredPermission === 'sql') return 'refused.onlyBuilder';
  if (error.details?.requiredPermission === 'builder') return 'refused.noQueries';
  return (typeof reason === 'string' && REFUSALS[reason]) || error.code;
}

export interface Envelope<T> {
  data: T;
  meta?: Record<string, unknown>;
}

type TokenGetter = () => string | null;

let getToken: TokenGetter = () => null;
let getOrganization: TokenGetter = () => null;
let getCustomer: TokenGetter = () => null;

/** Wired once by the session store; keeps http.ts free of store imports. */
export function setTokenGetter(getter: TokenGetter): void {
  getToken = getter;
}

export function setOrganizationGetter(getter: TokenGetter): void {
  getOrganization = getter;
}

/** The customer that a person of more than one has open, or that somebody of the team sees as. */
export function setCustomerGetter(getter: TokenGetter): void {
  getCustomer = getter;
}

/** Shared by JSON, downloads and streaming Studio requests. Never used by embed. */
export function studioHeaders(): Record<string, string> {
  const token = getToken();
  const organization = getOrganization();
  const customer = getCustomer();
  return token
    ? {
        Authorization: `Bearer ${token}`,
        ...(organization ? { 'X-Organization': organization } : {}),
        ...(customer ? { 'X-Customer': customer } : {}),
      }
    : {};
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
  const revision = sessionRevision();
  // A FormData body (file uploads) is passed through untouched: the browser
  // must set Content-Type itself so the multipart boundary matches.
  const isForm = typeof FormData !== 'undefined' && body instanceof FormData;

  let response: Response;
  try {
    response = await fetch(`${baseUrl}${path}`, {
      ...rest,
      signal: options.signal ? AbortSignal.any([options.signal, sessionSignal()]) : sessionSignal(),
      headers: {
        Accept: 'application/json',
        ...(body !== undefined && !isForm ? { 'Content-Type': 'application/json' } : {}),
        ...studioHeaders(),
        ...headers,
      },
      body: body === undefined ? undefined : isForm ? body : JSON.stringify(body),
    });
  } catch (error) {
    assertSession(revision);
    if (error instanceof DOMException && error.name === 'AbortError') throw error;
    throw new ApiError(0, 'http.network', 'Network request failed');
  }
  assertSession(revision);

  if (response.status === 204) {
    return { data: undefined as T };
  }

  let json: unknown = null;
  try {
    json = await response.json();
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error;
    // Non-JSON body (proxy error page, etc.) — handled below via status.
  }

  assertSession(revision);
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
  const revision = sessionRevision();

  let response: Response;
  try {
    response = await fetch(`${baseUrl}${path}`, {
      method: 'GET',
      signal: sessionSignal(),
      headers: {
        Accept: 'application/octet-stream, application/json',
        ...studioHeaders(),
      },
    });
  } catch (error) {
    assertSession(revision);
    if (error instanceof DOMException && error.name === 'AbortError') throw error;
    throw new ApiError(0, 'http.network', 'Network request failed');
  }
  assertSession(revision);

  if (!response.ok) {
    let body: unknown = null;
    try {
      body = await response.json();
    } catch {
      // Non-JSON error body — the status below is all we have.
    }
    assertSession(revision);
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

  const blob = await response.blob();
  assertSession(revision);
  return blob;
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
