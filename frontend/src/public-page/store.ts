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
import type { Block } from '@/shared/blocks/types';
import { PublicApi, PublicApiError } from './api';
import { widgetItems } from './lib/layout';
import {
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
  type FilterValues,
} from './lib/params';
import type { PublicDashboard, PublicRenderMeta } from './types';

export type PublicStatus = 'loading' | 'ready' | 'error' | 'gone';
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
  dashboard: PublicDashboard | null;
  cells: Record<string, CellState>;
  filterValues: FilterValues;
  fullscreenId: string | null;
  error: { code: string; message: string } | null;

  start(apiBase: string, token: string): void;
  loadDashboard(): Promise<void>;
  renderCell(widgetUlid: string): Promise<void>;
  applyFilter(key: string, value: string): void;
  clearFilters(): void;
  openFullscreen(widgetUlid: string): void;
  closeFullscreen(): void;
  /** Auto-refresh tick: re-render every cell with its CURRENT params. */
  refreshAll(): void;
}

// Module-level wiring (not state): keeping the api instance out of the store
// means JSON.stringify(state) can never leak it and tests can bind a fake.
let api: PublicApi | null = null;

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
    set({ status: isApi && e.status === 404 ? 'gone' : 'error', error: { code, message } });
  }

  /** Re-render exactly the cells whose resolved params changed. */
  function rerenderChanged(): void {
    const { dashboard, filterValues, cells, renderCell } = get();
    if (!dashboard) return;
    for (const item of widgetItems(dashboard.layout)) {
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
    dashboard: null,
    cells: {},
    filterValues: {},
    fullscreenId: null,
    error: null,

    start(apiBase, token) {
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
      set({ apiBase, token, status: 'loading', error: null });
      api = new PublicApi(apiBase, token);
    },

    async loadDashboard() {
      const { filterValues } = get();
      if (!api) return;
      try {
        const dashboard = await api.getDashboard();
        // Seed every cell as loading under its resolved params key, then fire
        // the renders (the key seals each response against staleness).
        const cells: Record<string, CellState> = {};
        // Text cards have no render — only widget items become cells.
        const renderable = widgetItems(dashboard.layout);
        for (const item of renderable) {
          cells[item.widget] = {
            status: 'loading',
            paramsKey: renderParamsKey(
              paramsForWidget(dashboard.filters, filterValues, item),
              dashboardFiltersForWidget(dashboard.filters, filterValues, item),
            ),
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
      const filters = dashboardFiltersForWidget(dashboard.filters, filterValues, item);
      const key = renderParamsKey(params, filters);
      const patch = (cell: Partial<CellState>) =>
        set((s) => ({
          cells: { ...s.cells, [widgetUlid]: { ...s.cells[widgetUlid], ...cell, paramsKey: key } },
        }));
      patch({ status: 'loading', error: undefined });
      try {
        const res = await (Object.keys(filters).length
          ? api.renderWidget(widgetUlid, params, filters)
          : api.renderWidget(widgetUlid, params));
        if (get().cells[widgetUlid]?.paramsKey !== key) return; // stale response
        patch({ status: 'ready', block: res.block, name: res.widget.name, meta: res.meta });
      } catch (e) {
        if (get().cells[widgetUlid]?.paramsKey !== key) return;
        // A 404 on a CELL means the link itself died (revoked mid-session) —
        // one dead cell would be a lie about the rest of the page.
        if (e instanceof PublicApiError && e.status === 404) {
          fail(e);
          return;
        }
        patch({ status: 'error', error: e instanceof Error ? e.message : 'Render failed' });
      }
    },

    applyFilter(key, value) {
      const { dashboard, filterValues } = get();
      if (!dashboard?.filters.some((f) => f.key === key)) return;
      const next = { ...filterValues };
      next[key] = value;
      set({ filterValues: next });
      rerenderChanged();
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
      for (const item of widgetItems(dashboard.layout)) void get().renderCell(item.widget);
    },
  };
});
