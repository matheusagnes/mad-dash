// REST client for the dashboards feature. Dashboards are draft CRUD in M1
// (publish/versions arrive in M3). The widget LIBRARY + RENDER calls also
// live here for now: dashboards are their only consumer until the widget
// builder feature lands and takes authoring over.
import { type ColumnSummary, type Reading, written } from '@/shared/table/reading';
import { api, http, ApiError } from '@/lib/http';
import {
  type Asked,
  askedParams,
  type Choices,
  choicesFrom,
  type FilterValues,
} from '@/shared/filters/filters';
import type { Told } from '@/shared/notes/figures';
import { validateBlock } from '@/shared/blocks/contract/validate';
import type { TableBlock } from '@/shared/blocks/types';
import type { LiveShown } from '@/shared/layout/LiveCard';
import type {
  Dashboard,
  DashboardFilterDef,
  DashboardShare,
  DashboardSummary,
  DashboardVersionDetail,
  DashboardVersionSnapshot,
  DashboardVersionSummary,
  EmbedTokenCreated,
  EmbedTokenPayload,
  EmbedTokenSummary,
  FigureSeries,
  LayoutSource,
  PublicLink,
  PublicLinkPayload,
  Sheet,
  WidgetRenderMeta,
  WidgetRenderResult,
  WidgetSummary,
} from './types';

export interface DashboardListResult {
  items: DashboardSummary[];
  meta: { page: number; perPage: number; total: number };
}

export interface CopyPayload {
  name: string;
  /** Each copied card is a new one, that changes by itself. */
  copyCards: boolean;
  collectionUlid: string | null;
  confirmAccess?: boolean;
}

export interface DashboardUpdatePayload {
  name?: string;
  description?: string | null;
  /** The whole document; the server also still accepts a bare item list. */
  layout?: LayoutSource;
  filters?: DashboardFilterDef[];
  /** null = auto-refresh off. Server whitelist: 30 | 60 | 300 | 900 | 1800. */
  refreshIntervalS?: number | null;
  /** The name of a saved theme. null = the usual look. Live, like the cadence. */
  theme?: string | null;
  /** Timeline ulids annotating this dashboard's charts. null = every timeline
   *  that applies (the default), [] = event markers off here. A LIVE setting,
   *  never part of the version snapshot. */
  timelines?: string[] | null;
}

function query(params: Record<string, string | number | undefined>): string {
  const pairs = Object.entries(params).filter(([, v]) => v !== undefined && v !== '');
  if (pairs.length === 0) return '';
  return `?${pairs.map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`).join('&')}`;
}

/** A widget where somebody sees it, with the filters and the reading of its table. */
export interface AskedWidget {
  widget: string;
  params: Record<string, string>;
  dashUlid?: string;
  mode?: 'draft';
  filters?: Record<string, string>;
  reading?: Reading;
}

/** What a card asks for. An empty reading is the first page of a table. */
export function asked(
  params: Record<string, string>,
  dashUlid: string | undefined,
  mode: 'draft' | undefined,
  filters: Record<string, string>,
  reading: Reading,
) {
  return {
    params: Object.keys(params).length > 0 ? JSON.stringify(params) : undefined,
    dash: dashUlid,
    mode,
    filters: Object.keys(filters).length > 0 ? JSON.stringify(filters) : undefined,
    reading: written(reading),
  };
}

export const dashboardsApi = {
  list: async (
    params: {
      search?: string;
      collection?: string;
      favorite?: string;
      verified?: string;
      form?: 'dashboard' | 'document';
      page?: number;
      perPage?: number;
    } = {},
  ): Promise<DashboardListResult> => {
    const envelope = await http<DashboardSummary[]>(`/api/v1/dashboards${query(params)}`, {
      method: 'GET',
    });
    return {
      items: envelope.data,
      meta: (envelope.meta ?? {
        page: 1,
        perPage: 25,
        total: envelope.data.length,
      }) as DashboardListResult['meta'],
    };
  },

  /**
   * The server resolves the document source (backend/boards): viewers get
   * the published version, editors too unless `mode=draft` asks for the
   * draft explicitly (the edit page always does).
   */
  get: (ulid: string, mode?: 'draft') =>
    api.get<Dashboard>(`/api/v1/dashboards/${ulid}${query({ mode })}`),

  create: (payload: {
    name: string;
    description?: string;
    form?: 'document';
    collectionUlid?: string;
  }) => api.post<Dashboard>('/api/v1/dashboards', payload),

  /** The numbers in the texts. */
  figures: (ulid: string, mode: 'draft' | undefined, asked: Record<string, string>) =>
    api.get<Told>(`/api/v1/dashboards/${ulid}/figures${query({ mode, ...asked })}`),

  /** The numbers of a question that a text could tell. */
  numbersOf: (widget: string, dash: string, asked: Record<string, string>) =>
    api.get<FigureSeries[]>(
      `/api/v1/widgets/${widget}/figures${query({ dash, mode: 'draft', ...asked })}`,
    ),

  /** The options of a filter that are read from the data, for the values of the others. */
  choices: async (ulid: string, key: string, asked: Asked): Promise<Choices> =>
    choicesFrom(
      await http<{ values: unknown[] }>(
        `/api/v1/dashboards/${ulid}/filters/${encodeURIComponent(key)}/options${query(askedParams(asked))}`,
        { method: 'GET' },
      ),
    ),

  /** Remembers the filters for the person, or forgets them when there are none. */
  keepFilters: (ulid: string, filters: FilterValues) =>
    Object.keys(filters).length > 0
      ? api.put<null>(`/api/v1/dashboards/${ulid}/chosen-filters`, { filters })
      : api.delete<null>(`/api/v1/dashboards/${ulid}/chosen-filters`),

  update: (ulid: string, payload: DashboardUpdatePayload) =>
    api.patch<Dashboard>(`/api/v1/dashboards/${ulid}`, payload),

  remove: (ulid: string) => api.delete<null>(`/api/v1/dashboards/${ulid}`),

  // ---- publish / versions (M3) ----

  /**
   * POST /dashboards/{ulid}/publish — snapshots the draft into a new version.
   * `meta.deduped` = the draft matched the last version byte-for-byte and no
   * version was created (the UI shows the "nothing changed" toast variant).
   */
  publish: async (
    ulid: string,
    notes?: string,
  ): Promise<{ version: DashboardVersionSummary; deduped: boolean }> => {
    const envelope = await http<DashboardVersionSummary>(`/api/v1/dashboards/${ulid}/publish`, {
      method: 'POST',
      body: notes ? { notes } : {},
    });
    return { version: envelope.data, deduped: Boolean(envelope.meta?.deduped) };
  },

  versions: async (ulid: string): Promise<DashboardVersionSummary[]> => {
    const envelope = await http<DashboardVersionSummary[]>(
      `/api/v1/dashboards/${ulid}/versions${query({ perPage: 100 })}`,
      { method: 'GET' },
    );
    return envelope.data;
  },

  /**
   * One frozen version, FLATTENED into DashboardVersionSnapshot. The wire
   * payload is the version row with a nested `snapshot` (layout, filters and
   * a ulid-KEYED widget map — VersionSnapshotter); consumers want a flat doc
   * with a widget LIST, and reading `.layout` off the raw row silently
   * yields undefined (which the diff reads as "no changes").
   */
  version: async (ulid: string, version: number): Promise<DashboardVersionSnapshot> => {
    const row = await api.get<DashboardVersionDetail>(
      `/api/v1/dashboards/${ulid}/versions/${version}`,
    );
    const snapshot = row.snapshot ?? {};
    return {
      version: row.version,
      layout: snapshot.layout ?? [],
      filters: snapshot.filters ?? [],
      widgets: Object.entries(snapshot.widgets ?? {}).map(([widgetUlid, widget]) => ({
        ulid: widgetUlid,
        name: widget?.name ?? '',
        kind: widget?.kind ?? '',
      })),
      createdAt: row.createdAt,
    };
  },

  /** Writes the snapshot back into the draft + appends a `rollback` version. */
  rollback: (ulid: string, version: number) =>
    api.post<DashboardVersionSummary>(`/api/v1/dashboards/${ulid}/versions/${version}/rollback`),

  // ---- share / embed (M3) ----

  getShare: (ulid: string) => api.get<DashboardShare>(`/api/v1/dashboards/${ulid}/share`),

  putShare: (ulid: string, payload: { orgShare: boolean; embedOrigins: string[] }) =>
    api.put<DashboardShare>(`/api/v1/dashboards/${ulid}/share`, payload),

  /**
   * Public link lifecycle. There is at most ONE active link per dashboard, so
   * these are singular routes: POST is idempotent (it returns the existing
   * link untouched) and DELETE revokes for good — re-creating afterwards
   * mints a different token, which is what makes revocation meaningful.
   */
  publicLinks: (ulid: string) => api.get<PublicLink[]>(`/api/v1/dashboards/${ulid}/public-links`),

  createPublicLink: (ulid: string, payload: PublicLinkPayload = {}) =>
    api.post<PublicLink>(`/api/v1/dashboards/${ulid}/public-link`, payload),

  revokePublicLink: (ulid: string, widget: string | null, customerUlid?: string) =>
    api.delete<null>(
      `/api/v1/dashboards/${ulid}/public-link${query({ widget: widget ?? undefined, customerUlid })}`,
    ),

  createEmbedToken: (ulid: string, payload: EmbedTokenPayload) =>
    api.post<EmbedTokenCreated>(`/api/v1/dashboards/${ulid}/embed-token`, payload),

  embedTokens: (dashUlid: string) =>
    api.get<EmbedTokenSummary[]>(`/api/v1/embed-tokens${query({ dash: dashUlid })}`),

  revokeEmbedToken: (jti: string) => api.delete<null>(`/api/v1/embed-tokens/${jti}`),

  /** Of a sheet that somebody is writing. The server keeps nothing. */
  calculateSheet: (sheet: Sheet) => api.post<TableBlock>('/api/v1/sheets/calculate', { sheet }),

  /** Quotes or the weather. What to ask for is a query. */
  live: (ask: string, locale: string) =>
    api.get<LiveShown>(`/api/v1/live?${ask}&locale=${encodeURIComponent(locale)}`),

  /** The ones of a card of the dashboard. */
  liveOf: (ulid: string, item: string, locale: string, isDraft: boolean) =>
    api.get<LiveShown>(
      `/api/v1/dashboards/${ulid}/live/${encodeURIComponent(item)}${query({ locale, mode: isDraft ? 'draft' : undefined })}`,
    ),

  /** A draft like this one, without its links, subscriptions and versions. */
  duplicate: (ulid: string, how: CopyPayload) =>
    api.post<Dashboard>(`/api/v1/dashboards/${ulid}/copies`, how),

  /** New cards like these. It gives the new ones by the old. */
  copyWidgets: (widgets: string[], how: Pick<CopyPayload, 'collectionUlid' | 'confirmAccess'>) =>
    api
      .post<{ copies: Record<string, string> }>('/api/v1/widgets/copies', { widgets, ...how })
      .then((made) => made.copies),

  /** Org widget library (AddWidgetModal), or with `dashboard` the widgets that are only for it.
   *  Paginated upstream; one page is plenty for the M1 picker. */
  widgets: async (
    params: { search?: string; kind?: string; ulids?: string; dashboard?: string } = {},
  ): Promise<WidgetSummary[]> => {
    const envelope = await http<WidgetSummary[]>(
      `/api/v1/widgets${query({ ...params, perPage: 100 })}`,
      { method: 'GET' },
    );
    return envelope.data;
  },

  /**
   * Deterministic server-side render of a widget (fresh SQL, block out).
   * `params` = resolved dashboard filter values for THIS widget; `dash`
   * gives the server the dashboard context (spec resolution + bindings).
   * The block is validated on the way in — an invalid block is an error,
   * never a half-rendered cell.
   *
   * `mode` MUST mirror the document being displayed: the editor draws the
   * DRAFT layout, so its cells ask for `mode=draft` — otherwise a widget
   * added after the last publish is drawn and then 404s, because the server
   * would resolve its spec from the published snapshot it is not part of.
   * The flag is editor-only server-side (viewers keep getting the snapshot).
   */
  render: async (
    widgetUlid: string,
    params: Record<string, string>,
    dashUlid?: string,
    mode?: 'draft',
    filters: Record<string, string> = {},
    reading: Reading = {},
  ): Promise<WidgetRenderResult> => {
    const qs = query({
      ...asked(params, dashUlid, mode, filters, reading),
      points: mode === 'draft' ? undefined : 1,
    });
    const envelope = await http<Omit<WidgetRenderResult, 'block' | 'meta'> & { block: unknown }>(
      `/api/v1/widgets/${widgetUlid}/render${qs}`,
      { method: 'GET' },
    );
    const block = validateBlock(envelope.data.block);
    if (!block) {
      throw new ApiError(200, 'widget.invalid_block', 'The rendered block failed validation.');
    }
    return {
      widget: envelope.data.widget,
      columns: envelope.data.columns ?? [],
      block,
      meta: (envelope.meta ?? {}) as WidgetRenderMeta,
    };
  },

  /** What a card asks, with the filters and the clicks of who reads it. */
  question: ({ widget, params, dashUlid, mode, filters = {}, reading = {} }: AskedWidget) =>
    api.get<{ datasetUlid: string; kind: 'model' | 'pivot'; spec: unknown }>(
      `/api/v1/widgets/${widget}/question${query(asked(params, dashUlid, mode, filters, reading))}`,
    ),

  /** One column of a table, summed up over all the rows that this person reads. */
  summarize: async (
    widgetUlid: string,
    column: string,
    params: Record<string, string>,
    dashUlid?: string,
    mode?: 'draft',
    filters: Record<string, string> = {},
    reading: Reading = {},
  ): Promise<ColumnSummary> => {
    const qs = query({ ...asked(params, dashUlid, mode, filters, reading), column });
    const { data } = await http<ColumnSummary>(`/api/v1/widgets/${widgetUlid}/summary${qs}`, {
      method: 'GET',
    });
    return data;
  },
};
