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
import type { HostInit } from '@/shared/bridge/protocol';
import type { OutboundInput } from '@/shared/bridge/protocol';
import type { Block, ThemeConfig } from '@/shared/blocks/types';
import { EmbedApi, EmbedApiError } from './api';
import { widgetItems } from './lib/layout';
import { paramsForWidget, stableParamsKey, type FilterValues } from './lib/params';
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
}

interface EmbedState {
  status: EmbedStatus;
  apiBase: string;
  dashboardUlid: string;
  /** Memory only — never serialized, never in URL/storage. */
  token: string | null;
  locale: string | null;
  dashboard: EmbedDashboard | null;
  cells: Record<string, CellState>;
  filterValues: FilterValues;
  fullscreenId: string | null;
  error: { code: string; message: string } | null;

  applyInit(msg: HostInit): void;
  applyTheme(theme: ThemeConfig): void;
  applyToken(token: string): void;
  loadDashboard(): Promise<void>;
  renderCell(widgetUlid: string): Promise<void>;
  applyFilter(key: string, value: string): void;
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
let emit: (msg: OutboundInput) => void = () => {};

/** Wired by the app once the host bridge exists (embed:error / embed:filter). */
export function bindBridge(send: (msg: OutboundInput) => void): void {
  emit = send;
}

/** Test seam: swap the API instance (store.test.ts binds a fake). */
export function bindApi(instance: EmbedApi | null): void {
  api = instance;
}

export const useEmbedStore = create<EmbedState>((set, get) => {
  /** Dashboard-level failure funnel: 401 → expired, else error; both emitted. */
  function fail(e: unknown): void {
    const isApi = e instanceof EmbedApiError;
    const code = isApi ? e.code : 'embed.unexpected';
    const message = e instanceof Error ? e.message : 'Unexpected error';
    const expired = isApi && e.status === 401;
    set({ status: expired ? 'expired' : 'error', error: { code, message } });
    emit({ type: 'embed:error', code: expired ? 'token.expired' : code, message });
  }

  /** Re-render exactly the cells whose resolved params changed. */
  function rerenderChanged(): void {
    const { dashboard, filterValues, cells, renderCell } = get();
    if (!dashboard) return;
    for (const item of widgetItems(dashboard.layout)) {
      const key = stableParamsKey(paramsForWidget(dashboard.filters, filterValues, item));
      if (cells[item.widget]?.paramsKey !== key) void renderCell(item.widget);
    }
  }

  return {
    status: 'connecting',
    apiBase: '',
    dashboardUlid: '',
    token: null,
    locale: null,
    dashboard: null,
    cells: {},
    filterValues: {},
    fullscreenId: null,
    error: null,

    applyInit(msg) {
      const session = msg.session ?? {};
      const apiBase = session.apiBase ?? '';
      const dashboardUlid = session.dashboardUlid ?? '';
      set({
        apiBase,
        dashboardUlid,
        token: session.token ?? null,
        locale: msg.locale ?? get().locale,
      });
      api = new EmbedApi(apiBase, () => useEmbedStore.getState().token);
      if (msg.theme) get().applyTheme(msg.theme);
    },

    applyTheme(theme) {
      if (typeof document === 'undefined') return;
      const root = document.documentElement;
      if (theme.mode) root.setAttribute('data-theme', theme.mode);
      // Single re-brand primitive: everything accent-ish derives from
      // --accent in embed.css via color-mix, so one property re-themes all.
      if (theme.accent) root.style.setProperty('--accent', theme.accent);
    },

    applyToken(token) {
      set({ token });
      // Host-driven refresh doubles as recovery: if the embed already fell
      // into 'expired', the fresh token retries the whole load.
      if (get().status === 'expired') {
        set({ status: 'connecting', error: null });
        void get().loadDashboard();
      }
    },

    async loadDashboard() {
      const { dashboardUlid, filterValues } = get();
      if (!api || !dashboardUlid) return;
      try {
        const dashboard = await api.getDashboard(dashboardUlid);
        // Seed every cell as loading under its resolved params key, then fire
        // the renders (the key seals each response against staleness).
        const cells: Record<string, CellState> = {};
        // Text cards have no render — only widget items become cells.
        const renderable = widgetItems(dashboard.layout);
        for (const item of renderable) {
          cells[item.widget] = {
            status: 'loading',
            paramsKey: stableParamsKey(paramsForWidget(dashboard.filters, filterValues, item)),
          };
        }
        set({ dashboard, cells, status: 'ready', error: null });
        for (const item of renderable) void get().renderCell(item.widget);
      } catch (e) {
        fail(e);
      }
    },

    async renderCell(widgetUlid) {
      const { dashboard, filterValues } = get();
      if (!api || !dashboard) return;
      const item = widgetItems(dashboard.layout).find((c) => c.widget === widgetUlid);
      if (!item) return;
      const params = paramsForWidget(dashboard.filters, filterValues, item);
      const key = stableParamsKey(params);
      const patch = (cell: Partial<CellState>) =>
        set((s) => ({
          cells: { ...s.cells, [widgetUlid]: { ...s.cells[widgetUlid], ...cell, paramsKey: key } },
        }));
      patch({ status: 'loading', error: undefined });
      try {
        const res = await api.renderWidget(widgetUlid, params);
        if (get().cells[widgetUlid]?.paramsKey !== key) return; // stale response
        patch({ status: 'ready', block: res.block, name: res.widget.name, meta: res.meta });
      } catch (e) {
        if (get().cells[widgetUlid]?.paramsKey !== key) return;
        if (e instanceof EmbedApiError && e.status === 401) {
          fail(e);
          return;
        }
        patch({ status: 'error', error: e instanceof Error ? e.message : 'Render failed' });
      }
    },

    applyFilter(key, value) {
      const { dashboard, filterValues } = get();
      const def = dashboard?.filters.find((f) => f.key === key);
      if (!def || def.locked) return; // locked filters are token-pinned
      const next = { ...filterValues };
      if (value === '') delete next[key];
      else next[key] = value;
      set({ filterValues: next });
      emit({ type: 'embed:filter', filters: next });
      rerenderChanged();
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
      for (const item of widgetItems(dashboard.layout)) void get().renderCell(item.widget);
    },
  };
});
