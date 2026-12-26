// Embed state (zustand). The host delivers session + theme + locale via
// host:init; from there everything is deterministic REST against the pinned
// snapshot: dashboard document + one rendered block per layout cell.
//
// Security invariants (tested in store.test.ts):
//   - the token lives ONLY in this in-memory store — never in the iframe URL,
//     never in localStorage/sessionStorage;
//   - a 401 flips the app to 'expired' + emits embed:error; refresh is
//     host-driven (host:token), which auto-retries the load.
// Filter changes re-render ONLY the cells whose resolved params actually
// changed (paramsKey comparison — the embed's cache-key analogue).
import { create } from 'zustand';
import type { HostFilterValues, HostHooks, HostInit } from '@/shared/bridge/protocol';
import type { OutboundInput } from '@/shared/bridge/protocol';
import type { Asked, Choices, Figures } from '@/shared/filters/filters';
import {
  carried,
  type ColumnSummary,
  isPart,
  type Reading,
  sortsOf,
  wholeOf,
} from '@/shared/table/reading';
import { type FileInTheMaking, makePdf } from '@/shared/export/follow';
import type { LiveShown } from '@/shared/layout/LiveCard';
import type { Block, ThemeConfig } from '@/shared/blocks/types';
import type { Point } from '@/shared/points/points';
import { setFormats } from '@/shared/formats';
import { applyPalette } from '@/shared/blocks/palette';
import { figureParams, lastOnly, type Told } from '@/shared/notes/figures';
import { fontCss, lookCss, writeStyle } from '@/shared/look';
import { EmbedApi, EmbedApiError } from './api';
import type { ShownTimeline } from '@/shared/timeline/types';
import type { Writer } from '@/shared/writes/types';
import { normalizeDoc, sourcesOf } from './lib/layout';
import {
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
  stableParamsKey,
  type FilterValues,
} from './lib/params';
import type { EmbedDashboard, EmbedRenderMeta } from './types';

export type EmbedStatus = 'connecting' | 'ready' | 'error' | 'expired';
export type CellStatus = 'loading' | 'ready' | 'error';

export interface CellState {
  status: CellStatus;
  /** Kept through re-renders so charts never blank while refetching. */
  block?: Block;
  name?: string;
  meta?: EmbedRenderMeta;
  error?: string;
  /** Render identity — stableParamsKey of the params used for this render. */
  paramsKey: string;
  /** How this visitor reads it, when it is a table. */
  reading?: Reading;
}

interface EmbedState {
  status: EmbedStatus;
  apiBase: string;
  dashboardUlid: string;
  /** What this shows when it is not a dashboard. */
  timelineUlid: string;
  timeline: ShownTimeline | null;
  /** Memory only — never serialized, never in URL/storage. */
  token: string | null;
  locale: string | null;
  dashboard: EmbedDashboard | null;
  cells: Record<string, CellState>;
  filterValues: FilterValues;
  /** The numbers in the texts. Undefined until they come. */
  figures?: Figures;
  fullscreenId: string | null;
  error: { code: string; message: string } | null;
  /** What the page asked to do in place of this. It counts only with a token that says so. */
  hooks: HostHooks;

  /** Site is the origin of the page that shows the iframe, when it is not ours. */
  applyInit(msg: HostInit, site?: string): void;
  applyTheme(theme: ThemeConfig): void;
  applyToken(token: string): void;
  applyHooks(hooks: HostHooks): void;
  /** Tells the page what was clicked. True when the card has nothing else to do. */
  tellClick(widgetUlid: string, point: Point): boolean;
  /** Tells the page where a link goes, when it is the one that opens them. */
  tellLink(url: string): boolean;
  /** Brings the dashboard, or the timeline. */
  load(): Promise<void>;
  loadDashboard(): Promise<void>;
  loadTimeline(): Promise<void>;
  renderCell(widgetUlid: string): Promise<void>;
  /** Brings the numbers in the texts, for the filters as they are. */
  tellFigures(locale: string): Promise<void>;
  /** Sort, filter or turn the page of a table. */
  readTable(widgetUlid: string, reading: Reading): void;
  summarize(widgetUlid: string, column: string): Promise<ColumnSummary>;
  /** The table with as many rows as a file made here may have. */
  wholeBlock(widgetUlid: string): Promise<Block | undefined>;
  /** The dashboard as a file, with the filters as they are. */
  pdf(
    locale: string,
    onProgress: (file: FileInTheMaking) => void,
    signal: AbortSignal,
  ): Promise<Blob>;
  /** One of the pictures in the dashboard. */
  picture(ulid: string): Promise<Blob>;
  /** For the cards that write. It is the same one until another dashboard comes. */
  writer(): Writer | undefined;
  /** The numbers of a live card, by its id. */
  live(item: string, locale: string): Promise<LiveShown>;
  /** Rejects when the server does not let a file be made. */
  askDownload(format: 'csv' | 'xlsx', widgetUlid?: string): Promise<void>;
  /** Changes some filters together, so each card is asked for once. */
  applyFilters(changes: FilterValues): void;
  /** Filters that the page of the customer sets. What the token locks is refused. */
  applyHostFilters(values: HostFilterValues): void;
  choices(key: string, asked: Asked): Promise<Choices>;
  clearFilters(): void;
  openFullscreen(widgetUlid: string): void;
  closeFullscreen(): void;
  /** Auto-refresh tick: re-render every cell with its CURRENT params. */
  refreshAll(): void;
}

// Module-level wiring (not state): the API instance and the bridge emitter.
// Keeping them out of the store means JSON.stringify(state) can never leak
// the api's internals and tests can bind fakes.
let api: EmbedApi | null = null;
let writer: Writer | undefined;
let emit: (msg: OutboundInput) => void = () => {};

/** The language that the numbers in the texts were asked in. */
let figuresIn = '';
const takeFigures = lastOnly<Told>();

/** Wired by the app once the host bridge exists (embed:error / embed:filter). */
export function bindBridge(send: (msg: OutboundInput) => void): void {
  emit = send;
}

/** Test seam: swap the API instance (store.test.ts binds a fake). */
export function bindApi(instance: EmbedApi | null): void {
  api = instance;
}

const NOTHING: HostHooks = {};

/** What the page does in place of this, which is nothing without the token for it. */
export function hooksOf({ dashboard, hooks }: Pick<EmbedState, 'dashboard' | 'hooks'>): HostHooks {
  return dashboard?.can?.includes('hooks') ? hooks : NOTHING;
}

/** A value as the controls of the page write it. */
function asText(value: NonNullable<HostFilterValues[string]>, between = ','): string {
  if (Array.isArray(value)) return value.map((one) => asText(one)).join(between);
  if (typeof value === 'boolean') return value ? '1' : '0';
  return String(value);
}

export const useEmbedStore = create<EmbedState>((set, get) => {
  let sessionEpoch = 0;
  /** The page of the customer chose the accent, which is also the first color of the charts. */
  let isBranded = false;
  /** It chose light or dark too. */
  let isPinned = false;
  /** The site that shows this, for the server to check. */
  let host: string | undefined;
  /** What the site asked for before there was a dashboard. */
  let waiting: HostFilterValues = {};

  /** Takes the values that the site may set, and tells it which ones it may not. */
  function hostValues(
    defs: EmbedDashboard['filters'],
    current: FilterValues,
    asked: HostFilterValues,
  ): FilterValues {
    const next = { ...current };
    const refused: string[] = [];
    for (const [key, value] of Object.entries(asked)) {
      const def = defs.find((f) => f.key === key);
      if (!def || def.locked) refused.push(key);
      else if (value === null) delete next[key];
      else next[key] = asText(value, def.type === 'date_range' ? '..' : ',');
    }
    if (refused.length > 0) {
      emit({
        type: 'embed:error',
        code: 'filter.refused',
        message: `The token does not let these filters change: ${refused.join(', ')}`,
      });
    }
    return next;
  }

  /** Dashboard-level failure funnel: 401 → expired, else error; both emitted. */
  function fail(e: unknown): void {
    const isApi = e instanceof EmbedApiError;
    const code = isApi ? e.code : 'embed.unexpected';
    const message = e instanceof Error ? e.message : 'Unexpected error';
    const expired = isApi && e.status === 401;
    set({ status: expired ? 'expired' : 'error', error: { code, message } });
    emit({ type: 'embed:error', code: expired ? 'token.expired' : code, message });
  }

  /** Puts on the colors, the letters and the formats of who published it. */
  function dress(shown: Pick<EmbedDashboard, 'look' | 'brand' | 'palette' | 'formats'>): void {
    const base = get().apiBase.replace(/\/api\/embed\/v1\/?$/, '');
    const { look } = shown;
    writeStyle('look', look ? lookCss(look) : '');
    writeStyle('font', fontCss(shown.brand, base));
    // The page around it has the last word.
    if (!isPinned && look && look.mode !== 'auto') {
      document.documentElement.setAttribute('data-theme', look.mode);
    }
    // The first color is the accent, which the page of the customer may have chosen.
    applyPalette(look?.palette ?? shown.palette, isBranded ? 1 : 0);
    setFormats(shown.formats);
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
    status: 'connecting',
    apiBase: '',
    dashboardUlid: '',
    timelineUlid: '',
    timeline: null,
    token: null,
    locale: null,
    dashboard: null,
    cells: {},
    filterValues: {},
    fullscreenId: null,
    error: null,
    hooks: {},

    applyInit(msg, site) {
      sessionEpoch += 1;
      host = site;
      waiting = msg.filters ?? {};
      const session = msg.session ?? {};
      const apiBase = session.apiBase ?? '';
      const dashboardUlid = session.dashboardUlid ?? '';
      set({
        status: 'connecting',
        dashboard: null,
        timeline: null,
        cells: {},
        filterValues: {},
        figures: undefined,
        fullscreenId: null,
        error: null,
        apiBase,
        dashboardUlid,
        timelineUlid: session.timelineUlid ?? '',
        token: session.token ?? null,
        locale: msg.locale ?? get().locale,
        hooks: msg.hooks ?? {},
      });
      api = new EmbedApi(
        apiBase,
        () => useEmbedStore.getState().token,
        () => useEmbedStore.getState().locale,
      );
      // Any card may show what was written.
      writer = api.writer(() => {
        for (const { widget } of sourcesOf(get().dashboard?.layout)) void get().renderCell(widget);
      });
      if (msg.theme) get().applyTheme(msg.theme);
    },

    applyTheme(theme) {
      if (typeof document === 'undefined') return;
      const root = document.documentElement;
      if (theme.mode) {
        isPinned = true;
        root.setAttribute('data-theme', theme.mode);
      }
      // Single re-brand primitive: everything accent-ish derives from
      // --accent in embed.css via color-mix, so one property re-themes all.
      if (theme.accent) {
        isBranded = true;
        root.style.setProperty('--accent', theme.accent);
        root.style.setProperty(
          '--accent-strong',
          'color-mix(in srgb, var(--accent) 82%, var(--ink))',
        );
        const { dashboard, timeline } = get();
        applyPalette((dashboard ?? timeline)?.look?.palette ?? dashboard?.palette, 1);
        root.style.removeProperty('--c-1');
      }
    },

    applyHooks(hooks) {
      set({ hooks });
    },

    tellClick(widgetUlid, { at, label }) {
      const { clicks } = hooksOf(get());
      if (!clicks) return false;
      const { '#': metric, ...places } = at;
      emit({
        type: 'embed:click',
        card: { ulid: widgetUlid, name: get().cells[widgetUlid]?.name ?? '' },
        label,
        values: Object.keys(places)
          .sort((one, other) => Number(one.slice(1)) - Number(other.slice(1)))
          .map((place) => places[place] ?? null),
        ...(typeof metric === 'string' ? { metric } : {}),
      });
      return clicks === 'only';
    },

    tellLink(url) {
      if (hooksOf(get()).links !== true) return false;
      emit({ type: 'embed:navigate', target: { url } });
      return true;
    },

    applyToken(token) {
      sessionEpoch += 1;
      set({
        token,
        status: 'connecting',
        dashboard: null,
        timeline: null,
        cells: {},
        figures: undefined,
        fullscreenId: null,
        error: null,
      });
      // Refresh permission metadata even for a still-active credential. Results
      // and controls from the previous scope disappear until bootstrap completes.
      void get().load();
    },

    load: () => (get().timelineUlid ? get().loadTimeline() : get().loadDashboard()),

    async loadTimeline() {
      const epoch = sessionEpoch;
      if (!api) return;
      try {
        const timeline = await api.getTimeline(get().timelineUlid, host);
        if (epoch !== sessionEpoch) return;
        dress(timeline);
        set({ timeline, status: 'ready', error: null });
        emit({ type: 'embed:loaded', name: timeline.name });
      } catch (e) {
        if (epoch === sessionEpoch) fail(e);
      }
    },

    async loadDashboard() {
      const { dashboardUlid } = get();
      const epoch = sessionEpoch;
      if (!api || !dashboardUlid) return;
      try {
        const dashboard = await api.getDashboard(dashboardUlid, host);
        if (epoch !== sessionEpoch) return;
        const adjustable = new Set(
          dashboard.filters.filter((def) => !def.locked).map((def) => def.key),
        );
        const kept = Object.fromEntries(
          Object.entries(get().filterValues).filter(([key]) => adjustable.has(key)),
        );
        const filterValues = hostValues(dashboard.filters, kept, waiting);
        waiting = {};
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
        set({ dashboard, filterValues, cells, status: 'ready', error: null });
        emit({ type: 'embed:loaded', name: dashboard.name });
        for (const item of renderable) void get().renderCell(item.widget);
      } catch (e) {
        if (epoch === sessionEpoch) fail(e);
      }
    },

    async renderCell(widgetUlid) {
      const epoch = sessionEpoch;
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
        if (epoch !== sessionEpoch || isStale()) return;
        patch({ status: 'ready', block: res.block, name: res.widget.name, meta: res.meta });
      } catch (e) {
        if (epoch !== sessionEpoch || isStale()) return;
        if (e instanceof EmbedApiError && e.status === 401) {
          fail(e);
          return;
        }
        patch({ status: 'error', error: e instanceof EmbedApiError ? e.code : undefined });
        // A way of reading that was refused would be refused again.
        if (reading && e instanceof EmbedApiError && e.status === 422) {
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
        api.figures(get().dashboardUlid, asked).catch(() => ({ figures: {}, failed: {} })),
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
      if (!api) throw new Error('There is no dashboard');
      const { filterValues: filters, cells } = get();
      return makePdf(api, { filters, sorts: sortsOf(cells) }, locale, onProgress, signal);
    },

    async picture(ulid) {
      if (!api) throw new Error('There is no dashboard');
      return api.picture(get().dashboardUlid, ulid);
    },

    writer() {
      return writer;
    },

    async live(item, locale) {
      if (!api) throw new Error('There is no dashboard');
      return api.live(get().dashboardUlid, item, locale);
    },

    async askDownload(format, widgetUlid) {
      await api?.download(format, widgetUlid);
    },

    async wholeBlock(widgetUlid) {
      const { block, meta } = get().cells[widgetUlid] ?? {};
      const asked = askFor(widgetUlid);
      if (!api || !asked || !isPart(meta?.table)) return block;
      const { params, filters, reading } = asked;
      return (await api.renderWidget(widgetUlid, params, filters, wholeOf(reading ?? {}))).block;
    },

    applyFilters(changes) {
      const { dashboard, filterValues } = get();
      const allowed = Object.entries(changes).filter(([key]) => {
        // Read-only under this token: pinned, or outside allow[].
        const def = dashboard?.filters.find((f) => f.key === key);
        return def && !def.locked;
      });
      if (allowed.length === 0) return;
      const next = { ...filterValues, ...Object.fromEntries(allowed) };
      set({ filterValues: next });
      emit({ type: 'embed:filter', filters: next });
      rerenderChanged();
    },

    applyHostFilters(values) {
      const { dashboard, filterValues } = get();
      if (!dashboard) {
        waiting = { ...waiting, ...values };
        return;
      }
      const next = hostValues(dashboard.filters, filterValues, values);
      if (stableParamsKey(next) === stableParamsKey(filterValues)) return;
      set({ filterValues: next });
      emit({ type: 'embed:filter', filters: next });
      rerenderChanged();
    },

    async choices(key, asked) {
      if (!api) throw new Error('There is no dashboard');
      return api.choices(get().dashboardUlid, key, asked);
    },

    clearFilters() {
      if (Object.keys(get().filterValues).length === 0) return;
      set({ filterValues: {} });
      emit({ type: 'embed:filter', filters: {} });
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
      // Never poll a dead session: an expired token would just re-emit the
      // same 401 on every tick.
      if (!dashboard || status !== 'ready') return;
      for (const item of sourcesOf(dashboard.layout)) void get().renderCell(item.widget);
      void get().tellFigures(figuresIn);
    },
  };
});
