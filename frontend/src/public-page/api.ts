// Public-page REST client — a plain class, deliberately WITHOUT TanStack
// Query, for the same reason the embed client is one: this page renders one
// published dashboard snapshot, so a ~60-line fetch wrapper plus the zustand
// cell cache replace a whole query runtime.
//
// The transport difference that defines this entry: THE TOKEN IS THE URL.
// There is no Authorization header, no postMessage handshake and no host page
// — the page reads the token out of its own path (/p/{token}) and self-fetches
// the same-origin public API with it. That is safe precisely because the
// token grants exactly one thing: read access to one published snapshot.
import { type Asked, askedParams, type Choices, choicesFrom } from '@/shared/filters/filters';
import type { FileInTheMaking } from '@/shared/export/follow';
import { type ColumnSummary, type Reading, written } from '@/shared/table/reading';
import type { LiveShown } from '@/shared/layout/LiveCard';
import type { Told } from '@/shared/notes/figures';
import { validateBlock } from '@/shared/blocks/contract/validate';
import type { PublicDashboard, PublicRenderResult } from './types';
import type { ShownTimeline } from '@/shared/timeline/types';

/** Typed error over the backend envelope `{error: {code, message, details}}`. */
export class PublicApiError extends Error {
  readonly status: number;
  readonly code: string;
  /**
   * `error.details` verbatim (never null, so callers can read it without a
   * guard). Some codes carry the numbers a UI has to state to be useful —
   * `ai.embed_limit_reached` sends {limit, period}, `rate_limit.exceeded`
   * sends {retryAfter} — and dropping them would leave only a vague message.
   */
  readonly details: Record<string, unknown>;

  constructor(status: number, code: string, message: string, details?: unknown) {
    super(message);
    this.name = 'PublicApiError';
    this.status = status;
    this.code = code;
    this.details =
      details !== null && typeof details === 'object' ? (details as Record<string, unknown>) : {};
  }
}

export interface Envelope<T> {
  data: T;
  meta?: Record<string, unknown>;
}

const KEY = 'md.link';

/** Until the tab is closed, so that reloading the page does not ask for the password again. */
function keptKey(token: string): string {
  try {
    const kept = JSON.parse(sessionStorage.getItem(KEY) ?? '{}') as {
      token?: string;
      key?: string;
    };
    return kept.token === token && typeof kept.key === 'string' ? kept.key : '';
  } catch {
    return '';
  }
}

function keepKey(token: string, key: string): void {
  try {
    sessionStorage.setItem(KEY, JSON.stringify({ token, key }));
  } catch {
    // Without storage, it is asked for again.
  }
}

/** Asks for what is behind a link, with its password when it has one. */
export class LinkClient {
  private readonly address: string;
  private readonly token: string;
  /** What the server gave for the password of the link. */
  protected key: string;

  constructor(apiBase: string, kind: string, token: string) {
    this.address = `${apiBase.replace(/\/+$/, '')}/${kind}/${encodeURIComponent(token)}`;
    this.token = token;
    this.key = keptKey(token);
  }

  /** Rejects when the password is not the one of the link. */
  async unlock(password: string): Promise<void> {
    const response = await this.send('/unlock', { password });
    const { data } = (await response.json()) as Envelope<{ key: string }>;
    this.key = data.key;
    keepKey(this.token, data.key);
  }

  protected async send(path: string, body?: unknown): Promise<Response> {
    let response: Response;
    try {
      response = await fetch(`${this.address}${path}`, {
        method: body === undefined ? 'GET' : 'POST',
        body: body === undefined ? undefined : JSON.stringify(body),
        headers: {
          Accept: 'application/json',
          ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
          ...(this.key === '' ? {} : { 'X-Link-Key': this.key }),
        },
        // Same-origin page, anonymous channel: never attach cookies, so a
        // signed-in visitor's session can never widen what this page reads.
        credentials: 'omit',
      });
    } catch {
      throw new PublicApiError(0, 'http.network', 'Network request failed');
    }

    if (!response.ok) {
      let json: unknown = null;
      try {
        json = await response.json();
      } catch {
        // Not JSON, like the error page of a proxy: the status says it.
      }
      const err = (
        json as { error?: { code?: string; message?: string; details?: unknown } } | null
      )?.error;
      throw new PublicApiError(
        response.status,
        err?.code ?? 'http.unexpected',
        err?.message ?? `HTTP ${response.status}`,
        err?.details,
      );
    }
    return response;
  }

  protected async get<T>(path: string): Promise<Envelope<T>> {
    return (await (await this.send(path)).json()) as Envelope<T>;
  }
}

export class PublicApi extends LinkClient {
  constructor(apiBase: string, token: string, kind: 'dashboards' | 'timelines' = 'dashboards') {
    super(apiBase, kind, token);
  }

  /** One of the pictures in the dashboard. An <img> cannot send the key of the password. */
  async picture(ulid: string): Promise<Blob> {
    return (await this.send(`/pictures/${encodeURIComponent(ulid)}`)).blob();
  }

  async live(item: string, locale: string): Promise<LiveShown> {
    const path = `/live/${encodeURIComponent(item)}?locale=${encodeURIComponent(locale)}`;
    return (await this.get<LiveShown>(path)).data;
  }

  /** Says that somebody opened the page, and the teams that use this browser. */
  async visited(organizations: string[]): Promise<void> {
    await this.send('/visits', { organizations });
  }

  /** Asks for the dashboard in PDF, which the server makes in the background. */
  async askPdf(filters: Record<string, string>, locale: string): Promise<FileInTheMaking> {
    const response = await this.send('/exports', { filters, locale });
    return ((await response.json()) as Envelope<FileInTheMaking>).data;
  }

  async findPdf(ulid: string): Promise<FileInTheMaking> {
    return (await this.get<FileInTheMaking>(`/exports/${ulid}`)).data;
  }

  async pdf(ulid: string): Promise<Blob> {
    return (await this.send(`/exports/${ulid}/file`)).blob();
  }

  /**
   * The published snapshot behind the link (name, layout, filters, widgets).
   *
   * `meta.ai` is a per-link capability flag rather than part of the snapshot,
   * so it is folded into the returned document as `aiEnabled` — that single
   * boolean is what decides whether the page ever downloads the assistant
   * chunk at all (see PublicApp's lazy import).
   */
  async getDashboard(): Promise<PublicDashboard> {
    const { data, meta } = await this.get<PublicDashboard>('');
    return { ...data, aiEnabled: meta?.ai === true, downloads: meta?.downloads === true };
  }

  async getTimeline(): Promise<ShownTimeline> {
    return (await this.get<ShownTimeline>('')).data;
  }

  /**
   * Deterministic server render of one widget. The block is validated through
   * the shared contract guard — a malformed block is an error here, never a
   * renderer crash downstream.
   */
  async renderWidget(
    ulid: string,
    params: Record<string, string>,
    filters: Record<string, string> = {},
    reading: Reading = {},
  ): Promise<PublicRenderResult> {
    const search = this.asked(params, filters, reading);
    search.set('points', '1');
    const { data, meta } = await this.get<Omit<PublicRenderResult, 'meta'>>(
      `/widgets/${encodeURIComponent(ulid)}/render?${search}`,
    );
    const block = validateBlock(data?.block);
    if (!block) {
      throw new PublicApiError(422, 'render.block_invalid', 'Widget returned an invalid block');
    }
    return {
      widget: data.widget,
      block,
      meta: (meta ?? {}) as PublicRenderResult['meta'],
    };
  }

  /** Asks before the browser makes a file of what is on the screen. The server may refuse. */
  async download(format: 'csv' | 'xlsx', widget?: string): Promise<void> {
    await this.send('/downloads', { format, widget });
  }

  /** The options of a filter that are read from the data, for the values of the others. */
  async choices(key: string, asked: Asked): Promise<Choices> {
    const search = new URLSearchParams(askedParams(asked));
    return choicesFrom(
      await this.get<{ values: unknown[] }>(
        `/filters/${encodeURIComponent(key)}/options?${search}`,
      ),
    );
  }

  /** The numbers in the texts. */
  async figures(asked: Record<string, string>): Promise<Told> {
    return (await this.get<Told>(`/figures?${new URLSearchParams(asked)}`)).data;
  }

  /** One column of a table, summed up over all its rows. */
  async summarize(
    ulid: string,
    column: string,
    params: Record<string, string>,
    filters: Record<string, string>,
    reading: Reading,
  ): Promise<ColumnSummary> {
    const search = this.asked(params, filters, reading);
    search.set('column', column);
    const { data } = await this.get<ColumnSummary>(
      `/widgets/${encodeURIComponent(ulid)}/summary?${search}`,
    );
    return data;
  }

  private asked(
    params: Record<string, string>,
    filters: Record<string, string>,
    reading: Reading,
  ): URLSearchParams {
    const search = new URLSearchParams();
    if (Object.keys(params).length) search.set('params', JSON.stringify(params));
    if (Object.keys(filters).length) search.set('filters', JSON.stringify(filters));
    // Even empty: it asks for the first page of a table, and not for all that fits.
    search.set('reading', written(reading));
    return search;
  }
}

/**
 * The link token out of the page's own path: `/p/{token}` or `/p/timeline/{token}` (64 hex
 * chars, the shape the backend route pattern accepts). It is '' for anything else, so
 * a truncated or hand-edited URL fails as "not found" rather than as a
 * request the server has to reject.
 */
export function tokenFromLocation(pathname: string): string {
  const match = /^\/p\/(?:timeline\/)?([0-9a-fA-F]{64})\/?$/.exec(pathname);
  return match ? match[1].toLowerCase() : '';
}

export const isTimeline = (pathname: string): boolean => pathname.startsWith('/p/timeline/');

/** The same for the posts to review, which are at /p/posts/{token}. */
export function reviewFromLocation(pathname: string): string | null {
  const match = /^\/p\/posts\/([^/]*)\/?$/.exec(pathname);
  if (!match) return null;
  return /^[0-9a-fA-F]{64}$/.test(match[1]) ? match[1].toLowerCase() : '';
}
