// Public-page state (zustand). Everything is deterministic REST against the
// dashboard's CURRENT PUBLISHED snapshot: the document, then one rendered
// block per layout cell.
//
// The embed store's whole handshake half is absent here on purpose. There is
// no host page, no postMessage, no token refresh and therefore no 'expired'
// state: the credential is the URL, and it is either live or revoked. A 404
// (revoked link, unpublished dashboard, bad token) is a terminal, unretryable
// state — offering "try again" would just be a slow way to say the same thing.
//
// Filter changes re-render ONLY the cells whose resolved params actually
// changed (paramsKey comparison), exactly as in the embed.
import { create } from 'zustand';
import { type FileInTheMaking, makePdf } from '@/shared/export/follow';
import { readAddress } from '@/shared/filters/address';
import type { Asked, Choices, Figures } from '@/shared/filters/filters';
import { carried, type ColumnSummary, type Reading } from '@/shared/table/reading';
import { teamsHere } from '@/shared/team-browser';
import type { LiveShown } from '@/shared/layout/LiveCard';
import type { Block } from '@/shared/blocks/types';
import { setFormats } from '@/shared/formats';
import { applyPalette } from '@/shared/blocks/palette';
import { figureParams, lastOnly, type Told } from '@/shared/notes/figures';
import { fontCss, lookCss, showIcon, writeStyle } from '@/shared/look';
import { PublicApi, PublicApiError } from './api';
import { normalizeDoc, sourcesOf } from './lib/layout';
import {
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
  type FilterValues,
} from './lib/params';
import type { PublicDashboard, PublicRenderMeta } from './types';
import type { ShownTimeline } from '@/shared/timeline/types';

export type PublicStatus = 'loading' | 'ready' | 'error' | 'gone' | 'locked';
export type CellStatus = 'loading' | 'ready' | 'error';

export interface CellState {
  status: CellStatus;
  /** Kept through re-renders so charts never blank while refetching. */
  block?: Block;
  name?: string;
  meta?: PublicRenderMeta;
  error?: string;
  /** Render identity — stableParamsKey of the params used for this render. */
  paramsKey: string;
  /** How this visitor reads it, when it is a table. */
  reading?: Reading;
}

interface PublicState {
  status: PublicStatus;
  /**
   * Kept alongside the client (which owns its own copy) because side features
   * loaded lazily — the AI assistant — talk to the same API without being
   * handed the PublicApi instance.
   */
  apiBase: string;
  token: string;
  /** What the link opens: one of the two, once it arrived. */
  kind: 'dashboards' | 'timelines';
  dashboard: PublicDashboard | null;
  timeline: ShownTimeline | null;
  cells: Record<string, CellState>;
  filterValues: FilterValues;
  /** The numbers in the texts. Undefined until they come. */
  figures?: Figures;
  fullscreenId: string | null;
  error: { code: string; message: string } | null;
  /** The language of the organization, which a link says before it asks for its password. */
  lockedLocale: string | null;

  start(apiBase: string, token: string, kind?: 'dashboards' | 'timelines'): void;
  load(): Promise<void>;
  loadTimeline(): Promise<void>;
  loadDashboard(): Promise<void>;
  /** Opens a link that has a password. Rejects when it is another one. */
  unlock(password: string): Promise<void>;
  renderCell(widgetUlid: string): Promise<void>;
  /** Brings the numbers in the texts, for the filters as they are. */
  tellFigures(locale: string): Promise<void>;
  /** Sort, filter or turn the page of a table. */
  readTable(widgetUlid: string, reading: Reading): void;
  summarize(widgetUlid: string, column: string): Promise<ColumnSummary>;
  /** The dashboard as a file, with the filters as they are. */
  pdf(
    locale: string,
    onProgress: (file: FileInTheMaking) => void,
    signal: AbortSignal,
  ): Promise<Blob>;
  /** One of the pictures in the dashboard. */
  picture(ulid: string): Promise<Blob>;
  /** The numbers of a live card, by its id. */
  live(item: string, locale: string): Promise<LiveShown>;
  /** Rejects when the server does not let a file be made. */
  askDownload(format: 'csv' | 'xlsx', widgetUlid?: string): Promise<void>;
  /** Changes some filters together, so each card is asked for once. */
  applyFilters(changes: FilterValues): void;
  choices(key: string, asked: Asked): Promise<Choices>;
  clearFilters(): void;
  openFullscreen(widgetUlid: string): void;
  closeFullscreen(): void;
  /** Auto-refresh tick: re-render every cell with its CURRENT params. */
  refreshAll(): void;
}

// Module-level wiring (not state): keeping the api instance out of the store
// means JSON.stringify(state) can never leak it and tests can bind a fake.
let api: PublicApi | null = null;
/** Whether this page already said that somebody is here. */
let isCounted = false;

/** The language that the numbers in the texts were asked in. */
let figuresIn = '';
const takeFigures = lastOnly<Told>();

/** Test seam: swap the API instance (store.test.ts binds a fake). */
export function bindApi(instance: PublicApi | null): void {
  api = instance;
}

export const usePublicStore = create<PublicState>((set, get) => {
  /**
   * Dashboard-level failure funnel. 404 is the ONE status the public channel
   * uses for "this link shows nothing" — revoked, disabled, unknown or
   * unpublished are deliberately indistinguishable — so it gets its own
   * terminal state instead of the retryable error screen.
   */
  function fail(e: unknown): void {
    const isApi = e instanceof PublicApiError;
    const code = isApi ? e.code : 'public.unexpected';
    const message = e instanceof Error ? e.message : 'Unexpected error';
    const statuses: Record<number, PublicStatus> = { 401: 'locked', 404: 'gone' };
    const { locale } = isApi ? e.details : {};
    set({
      status: (isApi && statuses[e.status]) || 'error',
      error: { code, message },
      lockedLocale: typeof locale === 'string' ? locale : null,
    });
  }

  /** Puts on the page the colors, the letters and the icon of the organization. */
  function dress({ look, brand }: Pick<PublicDashboard, 'look' | 'brand'>): void {
    const base = get().apiBase.replace(/\/api\/public\/v1\/?$/, '');
    writeStyle('look', look ? lookCss(look) : '');
    writeStyle('font', fontCss(brand, base));
    showIcon(brand, base);
    if (look && look.mode !== 'auto') {
      document.documentElement.setAttribute('data-theme', look.mode);
    }
  }

  /** A visit that is not counted is no reason to tell the visitor anything. */
  function count(client: PublicApi): void {
    if (isCounted) return;
    isCounted = true;
    client.visited(teamsHere()).catch(() => undefined);
  }

  /** What a cell asks for now. Other filters give another table, seen from its first page. */
  function askFor(widgetUlid: string) {
    const { dashboard, filterValues, cells } = get();
    const item = dashboard && sourcesOf(dashboard.layout).find((c) => c.widget === widgetUlid);
    if (!item) return null;
    const params = paramsForWidget(dashboard.filters, filterValues, item);
    const filters = dashboardFiltersForWidget(dashboard.filters, filterValues, item);
    const key = renderParamsKey(params, filters);
    const { reading, paramsKey } = cells[widgetUlid] ?? {};
    const isPast = (reading?.page ?? reading?.path) !== undefined && paramsKey !== key;
    return { params, filters, key, reading: reading && isPast ? carried(reading) : reading };
  }

  /** Re-render exactly the cells whose resolved params changed. */
  function rerenderChanged(): void {
    const { dashboard, filterValues, cells, renderCell } = get();
    if (!dashboard) return;
    for (const item of sourcesOf(dashboard.layout)) {
      const key = renderParamsKey(
        paramsForWidget(dashboard.filters, filterValues, item),
        dashboardFiltersForWidget(dashboard.filters, filterValues, item),
      );
      if (cells[item.widget]?.paramsKey !== key) void renderCell(item.widget);
    }
  }

  return {
    status: 'loading',
    apiBase: '',
    token: '',
    kind: 'dashboards',
    dashboard: null,
    timeline: null,
    cells: {},
    filterValues: {},
    fullscreenId: null,
    error: null,
    lockedLocale: null,

    start(apiBase, token, kind = 'dashboards') {
      if (token === '') {
        // A malformed /p/ URL never reaches the network: the same "gone"
        // screen a revoked link gets, with no request to enumerate against.
        // The client is dropped too, so no earlier token can be reused.
        api = null;
        set({
          status: 'gone',
          apiBase,
          token: '',
          error: { code: 'resource.not_found', message: 'Not found' },
        });
        return;
      }
      set({ apiBase, token, kind, status: 'loading', error: null });
      api = new PublicApi(apiBase, token, kind);
    },

    load: () => (get().kind === 'timelines' ? get().loadTimeline() : get().loadDashboard()),

    async loadTimeline() {
      if (!api) return;
      try {
        const timeline = await api.getTimeline();
        dress(timeline);
        setFormats(timeline.formats);
        set({ timeline, status: 'ready', error: null });
        count(api);
      } catch (e) {
        fail(e);
      }
    },

    async loadDashboard() {
      if (!api) return;
      try {
        const dashboard = await api.getDashboard();
        const { filters, layout } = dashboard;
        const search = new URLSearchParams(window.location.search);
        const asked = readAddress(search, filters, normalizeDoc(layout).tabs);
        // The address is how it opens. What the visitor chose since then stays.
        const filterValues = get().dashboard ? get().filterValues : asked.values;
        // Seed every cell as loading under its resolved params key, then fire
        // the renders (the key seals each response against staleness).
        const cells: Record<string, CellState> = {};
        // Text cards have no render — only widget items become cells.
        const renderable = sourcesOf(dashboard.layout);
        for (const item of renderable) {
          cells[item.widget] = {
            status: 'loading',
            paramsKey: renderParamsKey(
              paramsForWidget(dashboard.filters, filterValues, item),
              dashboardFiltersForWidget(dashboard.filters, filterValues, item),
            ),
          };
        }
        dress(dashboard);
        if (asked.theme) document.documentElement.setAttribute('data-theme', asked.theme);
        applyPalette(dashboard.look?.palette ?? dashboard.palette);
        setFormats(dashboard.formats);
        set({ dashboard, cells, filterValues, status: 'ready', error: null });
        for (const item of renderable) void get().renderCell(item.widget);
        count(api);
      } catch (e) {
        fail(e);
      }
    },

    async unlock(password) {
      await api?.unlock(password);
      set({ status: 'loading', error: null });
      await get().load();
    },

    async renderCell(widgetUlid) {
      const asked = askFor(widgetUlid);
      if (!api || !asked) return;
      const { params, filters, reading, key } = asked;
      const isStale = () => {
        const cell = get().cells[widgetUlid];
        return cell?.paramsKey !== key || cell.reading !== reading;
      };
      const patch = (cell: Partial<CellState>) =>
        set((s) => ({
          cells: {
            ...s.cells,
            [widgetUlid]: { ...s.cells[widgetUlid], ...cell, paramsKey: key, reading },
          },
        }));
      patch({ status: 'loading', error: undefined });
      try {
        const res = await api.renderWidget(widgetUlid, params, filters, reading);
        if (isStale()) return;
        patch({ status: 'ready', block: res.block, name: res.widget.name, meta: res.meta });
      } catch (e) {
        if (isStale()) return;
        // A 404 on a CELL means the link itself died (revoked mid-session), and a 401
        // that its password changed — one dead cell would be a lie about the rest.
        if (e instanceof PublicApiError && (e.status === 404 || e.status === 401)) {
          fail(e);
          return;
        }
        patch({ status: 'error', error: e instanceof PublicApiError ? e.code : undefined });
        // A way of reading that was refused would be refused again.
        if (reading && e instanceof PublicApiError && e.status === 422) {
          set((s) => ({
            cells: { ...s.cells, [widgetUlid]: { ...s.cells[widgetUlid], reading: undefined } },
          }));
        }
      }
    },

    async tellFigures(locale) {
      const { dashboard, filterValues } = get();
      if (!api || !dashboard) return;
      figuresIn = locale;
      if (!normalizeDoc(dashboard.layout).figures?.length) {
        set({ figures: {} });
        return;
      }
      const asked = figureParams(dashboard.filters, filterValues, locale);
      await takeFigures(
        // Without them the texts say that there is no number, and the cards are still right.
        api.figures(asked).catch(() => ({ figures: {}, failed: {} })),
        ({ figures }) => set({ figures }),
      );
    },

    readTable(widgetUlid, reading) {
      set((s) => ({
        cells: { ...s.cells, [widgetUlid]: { ...s.cells[widgetUlid], reading } },
      }));
      void get().renderCell(widgetUlid);
    },

    async summarize(widgetUlid, column) {
      const asked = askFor(widgetUlid);
      if (!api || !asked) throw new Error('There is no table to sum up');
      return api.summarize(widgetUlid, column, asked.params, asked.filters, asked.reading ?? {});
    },

    async pdf(locale, onProgress, signal) {
      const from = api;
      if (!from) throw new Error('There is no dashboard');
      return makePdf(from, get().filterValues, locale, onProgress, signal);
    },

    async picture(ulid) {
      if (!api) throw new Error('There is no dashboard');
      return api.picture(ulid);
    },

    async live(item, locale) {
      if (!api) throw new Error('There is no dashboard');
      return api.live(item, locale);
    },

    async askDownload(format, widgetUlid) {
      await api?.download(format, widgetUlid);
    },

    applyFilters(changes) {
      const { dashboard, filterValues } = get();
      const allowed = Object.entries(changes).filter(([key]) => {
        const def = dashboard?.filters.find((f) => f.key === key);
        return def !== undefined;
      });
      if (allowed.length === 0) return;
      const next = { ...filterValues, ...Object.fromEntries(allowed) };
      set({ filterValues: next });
      rerenderChanged();
    },

    async choices(key, asked) {
      if (!api) throw new Error('There is no dashboard');
      return api.choices(key, asked);
    },

    clearFilters() {
      if (Object.keys(get().filterValues).length === 0) return;
      set({ filterValues: {} });
      rerenderChanged();
    },

    openFullscreen(widgetUlid) {
      set({ fullscreenId: widgetUlid });
    },

    closeFullscreen() {
      set({ fullscreenId: null });
    },

    refreshAll() {
      const { dashboard, status } = get();
      // Never poll a dead link: a revoked token would just re-emit 404s.
      if (!dashboard || status !== 'ready') return;
      for (const item of sourcesOf(dashboard.layout)) void get().renderCell(item.widget);
      void get().tellFigures(figuresIn);
    },
  };
});
