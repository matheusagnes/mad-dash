// Embed REST client — a plain class, deliberately WITHOUT TanStack Query:
// the iframe renders one pinned dashboard snapshot, so a ~60-line fetch
// wrapper + the zustand cell cache replace a whole query runtime (bundle
// isolation; the studio keeps TanStack).
//
// The Bearer token comes from the host via postMessage (host:init /
// host:token) and is read through a getter on every request — refreshes need
// no re-wiring. The token NEVER appears in a URL; params travel as a single
// `params` query arg (JSON), credentials only in the Authorization header.
import { type Asked, askedParams, type Choices, choicesFrom } from '@/shared/filters/filters';
import type { FileInTheMaking } from '@/shared/export/follow';
import { type ColumnSummary, type Reading, written } from '@/shared/table/reading';
import type { LiveShown } from '@/shared/layout/LiveCard';
import type { Told } from '@/shared/notes/figures';
import { validateBlock } from '@/shared/blocks/contract/validate';
import {
  askedOf,
  type Writer,
  type WriteRecord,
  type WriteTarget,
  type Written,
} from '@/shared/writes/types';
import type { ShownTimeline } from '@/shared/timeline/types';
import type { EmbedDashboard, EmbedRenderResult } from './types';

/** Typed error over the backend envelope `{error: {code, message, details}}`. */
export class EmbedApiError extends Error {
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
    this.name = 'EmbedApiError';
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

export class EmbedApi {
  private readonly apiBase: string;
  private readonly getToken: () => string | null;

  private readonly getLocale: () => string | null;

  constructor(
    apiBase: string,
    getToken: () => string | null,
    getLocale: () => string | null = () => null,
  ) {
    this.apiBase = apiBase.replace(/\/+$/, '');
    this.getToken = getToken;
    this.getLocale = getLocale;
  }

  /** The language that the page chose, for what the organization wrote in it. */
  private speak(search: URLSearchParams): void {
    const locale = this.getLocale();
    if (locale) search.set('locale', locale);
  }

  private get<T>(path: string): Promise<Envelope<T>> {
    return this.send<T>(path);
  }

  private async send<T>(path: string, body?: unknown): Promise<Envelope<T>> {
    const response = await this.request(path, body);
    return response.status === 204 ? { data: undefined as T } : response.json();
  }

  private async request(path: string, body?: unknown): Promise<Response> {
    const token = this.getToken();
    let response: Response;
    try {
      response = await fetch(`${this.apiBase}${path}`, {
        method: body === undefined ? 'GET' : 'POST',
        body: body === undefined ? undefined : JSON.stringify(body),
        headers: {
          Accept: 'application/json',
          ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
      });
    } catch {
      throw new EmbedApiError(0, 'http.network', 'Network request failed');
    }

    if (!response.ok) {
      let err: { code?: string; message?: string; details?: unknown } | undefined;
      try {
        err = (await response.json())?.error;
      } catch {
        // Non-JSON body (proxy error page, …) — the status says enough.
      }
      throw new EmbedApiError(
        response.status,
        err?.code ?? 'http.unexpected',
        err?.message ?? `HTTP ${response.status}`,
        err?.details,
      );
    }
    return response;
  }

  /** Asks for the dashboard in PDF, which the server makes in the background. */
  async askPdf(filters: Record<string, string>, locale: string): Promise<FileInTheMaking> {
    return (await this.send<FileInTheMaking>('/exports', { filters, locale })).data;
  }

  async findPdf(ulid: string): Promise<FileInTheMaking> {
    return (await this.get<FileInTheMaking>(`/exports/${ulid}`)).data;
  }

  async pdf(ulid: string): Promise<Blob> {
    return (await this.request(`/exports/${ulid}/file`)).blob();
  }

  /** One of the pictures in the dashboard. An <img> cannot send the token. */
  async picture(dashboard: string, ulid: string): Promise<Blob> {
    const token = this.getToken();
    const response = await fetch(
      `${this.apiBase}/dashboards/${encodeURIComponent(dashboard)}/pictures/${encodeURIComponent(ulid)}`,
      { headers: token ? { Authorization: `Bearer ${token}` } : {} },
    );
    if (!response.ok) throw new EmbedApiError(response.status, 'http.unexpected', 'No picture');
    return response.blob();
  }

  async live(dashboard: string, item: string, locale: string): Promise<LiveShown> {
    const path = `/dashboards/${encodeURIComponent(dashboard)}/live/${encodeURIComponent(item)}`;
    return (await this.get<LiveShown>(`${path}?locale=${encodeURIComponent(locale)}`)).data;
  }

  /**
   * The dashboard snapshot pinned by the token (name, layout, filters, widgets).
   *
   * `meta.ai` is a per-token capability flag, not part of the frozen snapshot,
   * so it is folded into the returned document as `aiEnabled` — that single
   * boolean is what decides whether the embed ever downloads the assistant
   * chunk at all (see EmbedApp's lazy import).
   */
  async getDashboard(ulid: string, host?: string): Promise<EmbedDashboard> {
    const search = new URLSearchParams(host ? { host } : {});
    this.speak(search);
    const { data, meta } = await this.get<EmbedDashboard>(
      `/dashboards/${encodeURIComponent(ulid)}?${search}`,
    );
    return {
      ...data,
      aiEnabled: meta?.ai === true,
      downloads: meta?.downloads === true,
      can: Array.isArray(meta?.can) ? (meta.can as string[]) : [],
    };
  }

  async getTimeline(ulid: string, host?: string): Promise<ShownTimeline> {
    const search = new URLSearchParams(host ? { host } : {});
    return (await this.get<ShownTimeline>(`/timelines/${encodeURIComponent(ulid)}?${search}`)).data;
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
  ): Promise<EmbedRenderResult> {
    const search = this.asked(params, filters, reading);
    search.set('points', '1');
    const { data, meta } = await this.get<Omit<EmbedRenderResult, 'meta'>>(
      `/widgets/${encodeURIComponent(ulid)}/render?${search}`,
    );
    const block = validateBlock(data?.block);
    if (!block) {
      throw new EmbedApiError(422, 'render.block_invalid', 'Widget returned an invalid block');
    }
    return {
      widget: data.widget,
      block,
      meta: (meta ?? {}) as EmbedRenderResult['meta'],
    };
  }

  /** Writes in what the token of the embed names, inside of the values that it locks. */
  writer(wrote: () => void): Writer {
    const at = (ulid: string, rest = '') => `/writes/${encodeURIComponent(ulid)}${rest}`;
    return {
      target: async (ulid) => (await this.get<WriteTarget>(at(ulid))).data,
      records: async (ulid, asked) => {
        const { data, meta } = await this.get<WriteRecord[]>(
          at(ulid, `/records?${askedOf(asked)}`),
        );
        return { rows: data, page: Number(meta?.page), more: meta?.more === true };
      },
      change: async (ulid, request, changes) =>
        (await this.send<Written>(at(ulid, '/changes'), { request, changes })).data,
      call: async (ulid, request, values) =>
        (await this.send<Written>(at(ulid, '/calls'), { request, values })).data,
      past: async (ulid) => (await this.get<Written[]>(at(ulid, '/changes'))).data,
      undo: async (ulid, change) =>
        (await this.send<Written>(at(ulid, `/changes/${encodeURIComponent(change)}/undo`), {}))
          .data,
      wrote,
    };
  }

  /** Asks before the browser makes a file of what is on the screen. The server may refuse. */
  async download(format: 'csv' | 'xlsx', widget?: string): Promise<void> {
    await this.send(`/downloads`, { format, widget });
  }

  /** The options of a filter that are read from the data, for the values of the others. */
  async choices(dashboard: string, key: string, asked: Asked): Promise<Choices> {
    const search = new URLSearchParams(askedParams(asked));
    this.speak(search);
    return choicesFrom(
      await this.get<{ values: unknown[] }>(
        `/dashboards/${encodeURIComponent(dashboard)}/filters/${encodeURIComponent(key)}/options?${search}`,
      ),
    );
  }

  /** The numbers in the texts. */
  async figures(dashboard: string, asked: Record<string, string>): Promise<Told> {
    return (
      await this.get<Told>(
        `/dashboards/${encodeURIComponent(dashboard)}/figures?${new URLSearchParams(asked)}`,
      )
    ).data;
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
    this.speak(search);
    if (Object.keys(params).length) search.set('params', JSON.stringify(params));
    if (Object.keys(filters).length) search.set('filters', JSON.stringify(filters));
    // Even empty: it asks for the first page of a table, and not for all that fits.
    search.set('reading', written(reading));
    return search;
  }
}
