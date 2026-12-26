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
import type { ColumnSummary, Reading } from '@/shared/table/reading';
import { validateBlock } from '@/shared/blocks/contract/validate';
import type { PublicDashboard, PublicRenderResult } from './types';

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

interface Envelope<T> {
  data: T;
  meta?: Record<string, unknown>;
}

export class PublicApi {
  private readonly apiBase: string;
  private readonly token: string;

  constructor(apiBase: string, token: string) {
    this.apiBase = apiBase.replace(/\/+$/, '');
    this.token = token;
  }

  private async send(path: string, init: RequestInit = {}): Promise<Response> {
    let response: Response;
    try {
      response = await fetch(
        `${this.apiBase}/dashboards/${encodeURIComponent(this.token)}${path}`,
        {
          ...init,
          headers: { Accept: 'application/json', ...init.headers },
          // Same-origin page, anonymous channel: never attach cookies, so a
          // signed-in visitor's session can never widen what this page reads.
          credentials: 'omit',
        },
      );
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

  private async get<T>(path: string): Promise<Envelope<T>> {
    return (await (await this.send(path)).json()) as Envelope<T>;
  }

  /** Asks for the dashboard in PDF, which the server makes in the background. */
  async askPdf(filters: Record<string, string>, locale: string): Promise<FileInTheMaking> {
    const response = await this.send('/exports', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ filters, locale }),
    });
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
    await this.send('/downloads', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ format, widget }),
    });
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
    search.set('reading', JSON.stringify(reading));
    return search;
  }
}

/**
 * The link token out of the page's own path: `/p/{token}` (64 hex chars, the
 * shape the backend route pattern accepts). Returns '' for anything else, so
 * a truncated or hand-edited URL fails as "not found" rather than as a
 * request the server has to reject.
 */
export function tokenFromLocation(pathname: string): string {
  const match = /^\/p\/([0-9a-fA-F]{64})\/?$/.exec(pathname);
  return match ? match[1].toLowerCase() : '';
}
