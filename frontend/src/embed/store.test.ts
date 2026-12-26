// Embed store tests (node): init/session handling, the token-safety
// invariants (never in a URL, never in Web Storage), filter → re-render
// pruning (only cells whose resolved params changed), and the 401 → expired
// funnel with host-driven recovery.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PROTOCOL_VERSION, type OutboundMessage } from '@/shared/bridge/protocol';
import { EmbedApi, EmbedApiError } from './api';
import { bindApi, bindBridge, useEmbedStore } from './store';
import type { HostFilterValues, OutboundInput } from '@/shared/bridge/protocol';
import type { EmbedDashboard } from './types';

const TOKEN = 'jwt-embed-secret-token';

const init = (over: Record<string, unknown> = {}) => ({
  v: PROTOCOL_VERSION,
  type: 'host:init' as const,
  session: { apiBase: 'https://dash.example/api/embed/v1', dashboardUlid: 'dash01', token: TOKEN },
  ...over,
});

const dashboard: EmbedDashboard = {
  name: 'Vendas',
  layout: [
    { widget: 'w1', x: 0, y: 0, w: 6, h: 4 },
    { widget: 'w2', x: 6, y: 0, w: 6, h: 4, bindings: { region: { target: 'ignore' } } },
  ],
  filters: [
    { key: 'region', label: 'Region', type: 'select', options: [{ value: 'sul', label: 'Sul' }] },
    { key: 'uf', label: 'UF', type: 'select', locked: true, default: 'RS' },
  ],
  widgets: [
    { ulid: 'w1', name: 'Widget 1', kind: 'sql' },
    { ulid: 'w2', name: 'Widget 2', kind: 'sql' },
  ],
};

const kpiBlock = { type: 'kpis', items: [{ label: 'Total', value: '1' }] };

function fakeApi() {
  return {
    getDashboard: vi.fn().mockResolvedValue(structuredClone(dashboard)),
    renderWidget: vi.fn().mockImplementation((ulid: string) =>
      Promise.resolve({
        widget: { ulid, name: `Widget ${ulid}`, kind: 'sql' },
        block: structuredClone(kpiBlock),
        meta: {},
      }),
    ),
  };
}
type Fake = ReturnType<typeof fakeApi>;
const install = (f: Fake) => bindApi(f as unknown as EmbedApi);

function memoryStorage() {
  const map = new Map<string, string>();
  return {
    getItem: (k: string) => map.get(k) ?? null,
    setItem: (k: string, v: string) => void map.set(k, v),
    removeItem: (k: string) => void map.delete(k),
    clear: () => map.clear(),
    get length() {
      return map.size;
    },
    key: (i: number) => [...map.keys()][i] ?? null,
    dump: () => JSON.stringify([...map.entries()]),
  };
}

beforeEach(() => {
  useEmbedStore.setState({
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
  });
  bindBridge(() => {});
  bindApi(null);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('applyInit', () => {
  it('stores the session in memory and only in memory (no Web Storage)', () => {
    const local = memoryStorage();
    const session = memoryStorage();
    vi.stubGlobal('localStorage', local);
    vi.stubGlobal('sessionStorage', session);

    useEmbedStore.getState().applyInit(init({ locale: 'pt-BR' }));

    const s = useEmbedStore.getState();
    expect(s.token).toBe(TOKEN);
    expect(s.apiBase).toBe('https://dash.example/api/embed/v1');
    expect(s.dashboardUlid).toBe('dash01');
    expect(s.locale).toBe('pt-BR');
    expect(local.length).toBe(0);
    expect(session.length).toBe(0);
    expect(local.dump()).not.toContain(TOKEN);
    expect(session.dump()).not.toContain(TOKEN);
  });
});

describe('token transport (EmbedApi over fetch)', () => {
  it('sends the token ONLY as a Bearer header — never in the URL', async () => {
    const calls: Array<{ url: string; auth: string | undefined }> = [];
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation((url: string, opts: RequestInit) => {
        calls.push({
          url,
          auth: (opts.headers as Record<string, string>).Authorization,
        });
        return Promise.resolve(
          new Response(JSON.stringify({ data: structuredClone(dashboard) }), { status: 200 }),
        );
      }),
    );

    const api = new EmbedApi('https://dash.example/api/embed/v1', () => TOKEN);
    await api.getDashboard('dash01');
    await expect(api.renderWidget('w1', { region: 'sul' })).rejects.toThrow(); // dashboard body → invalid block
    expect(calls).toHaveLength(2);
    for (const c of calls) {
      expect(c.url).not.toContain(TOKEN);
      expect(c.auth).toBe(`Bearer ${TOKEN}`);
    }
    expect(calls[1].url).toContain('params=');
  });

  it('maps the backend error envelope onto EmbedApiError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({ error: { code: 'embed.token_expired', message: 'expired' } }),
          {
            status: 401,
          },
        ),
      ),
    );
    const api = new EmbedApi('/api/embed/v1', () => TOKEN);
    const err = await api.getDashboard('dash01').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(EmbedApiError);
    expect((err as EmbedApiError).status).toBe(401);
    expect((err as EmbedApiError).code).toBe('embed.token_expired');
  });
});

describe('loadDashboard / applyFilters', () => {
  it('loads the snapshot and renders every cell once', async () => {
    useEmbedStore.getState().applyInit(init());
    const f = fakeApi();
    install(f);

    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => {
      const { cells } = useEmbedStore.getState();
      expect(cells.w1?.status).toBe('ready');
      expect(cells.w2?.status).toBe('ready');
    });
    expect(useEmbedStore.getState().status).toBe('ready');
    expect(f.renderWidget).toHaveBeenCalledTimes(2);
  });

  it('re-renders ONLY the cells the filter reaches', async () => {
    useEmbedStore.getState().applyInit(init());
    const f = fakeApi();
    install(f);
    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w2?.status).toBe('ready'));
    f.renderWidget.mockClear();

    // w1 auto-binds `region`; w2 has an explicit 'ignore' binding for it.
    useEmbedStore.getState().applyFilters({ region: 'sul' });
    await vi.waitFor(() => expect(f.renderWidget).toHaveBeenCalled());
    expect(f.renderWidget).toHaveBeenCalledTimes(1);
    // Locked `uf` (default RS) always resolves; the new region joins it.
    expect(f.renderWidget).toHaveBeenCalledWith(
      'w1',
      { region: 'sul', uf: 'RS' },
      { region: 'sul', uf: 'RS' },
      undefined,
    );
  });

  it('emits embed:filter and prunes no-op changes', async () => {
    useEmbedStore.getState().applyInit(init());
    const f = fakeApi();
    install(f);
    const sent: OutboundMessage[] = [];
    bindBridge((m) => sent.push(m as OutboundMessage));
    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w1?.status).toBe('ready'));
    f.renderWidget.mockClear();

    useEmbedStore.getState().applyFilters({ region: 'sul' });
    expect(sent.some((m) => m.type === 'embed:filter')).toBe(true);
    await vi.waitFor(() => expect(f.renderWidget).toHaveBeenCalledTimes(1));

    // Same value again → same paramsKey on every cell → zero re-renders.
    f.renderWidget.mockClear();
    useEmbedStore.getState().applyFilters({ region: 'sul' });
    expect(f.renderWidget).not.toHaveBeenCalled();
  });

  it('ignores applyFilters on locked defs', () => {
    useEmbedStore.getState().applyInit(init());
    useEmbedStore.setState({ dashboard: structuredClone(dashboard) });
    useEmbedStore.getState().applyFilters({ uf: 'SP' });
    expect(useEmbedStore.getState().filterValues).toEqual({});
  });
});

describe('expiry funnel', () => {
  it('401 → status expired + embed:error; host:token retries the load', async () => {
    useEmbedStore.getState().applyInit(init());
    const f = fakeApi();
    f.getDashboard.mockRejectedValueOnce(new EmbedApiError(401, 'embed.token_expired', 'expired'));
    install(f);
    const sent: OutboundMessage[] = [];
    bindBridge((m) => sent.push(m as OutboundMessage));

    await useEmbedStore.getState().loadDashboard();
    expect(useEmbedStore.getState().status).toBe('expired');
    expect(sent).toContainEqual(
      expect.objectContaining({ type: 'embed:error', code: 'token.expired' }),
    );

    // Host-driven refresh recovers without a reload.
    useEmbedStore.getState().applyToken('fresh-token');
    expect(useEmbedStore.getState().token).toBe('fresh-token');
    await vi.waitFor(() => expect(useEmbedStore.getState().status).toBe('ready'));
  });
});

describe('drill-down (filter mode — the only embed mode)', () => {
  it('a resolved drill click applies the filter and re-renders only bound cells', async () => {
    const { chartHit, drillMetaOf, resolveDrill } = await import('@/shared/blocks/drill');

    useEmbedStore.getState().applyInit(init());
    const f = fakeApi();
    // w1 renders a drillable bar: per-item k + meta.drill from the server.
    f.renderWidget.mockImplementation((ulid: string) =>
      Promise.resolve({
        widget: { ulid, name: `Widget ${ulid}`, kind: 'sql' },
        block:
          ulid === 'w1'
            ? {
                type: 'bar',
                data: [{ label: 'Sul', value: 10, k: { region: 'sul' } }],
              }
            : structuredClone(kpiBlock),
        meta:
          ulid === 'w1'
            ? { drill: { mode: 'filter', emit: [{ as: 'region' }], autoBind: true } }
            : {},
      }),
    );
    install(f);
    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w1?.status).toBe('ready'));
    f.renderWidget.mockClear();

    // What EmbedWidgetCell does on a chart click, against the cell cache.
    const cell = useEmbedStore.getState().cells.w1;
    const drill = drillMetaOf(cell?.meta);
    expect(drill?.mode).toBe('filter');
    const hit = chartHit(cell!.block!, { dataIndex: 0 });
    expect(hit).toEqual({ region: 'sul' });
    const nonLockedKeys = (useEmbedStore.getState().dashboard?.filters ?? [])
      .filter((d) => d.locked !== true)
      .map((d) => d.key);
    const action = resolveDrill(drill!, hit!, nonLockedKeys);
    expect(action).toEqual({ kind: 'filter', entries: [['region', 'sul']] });
    if (action?.kind !== 'filter') return;
    useEmbedStore.getState().applyFilters(Object.fromEntries(action.entries));

    // w1 auto-binds `region`; w2 explicitly ignores it → exactly one re-render.
    await vi.waitFor(() => expect(f.renderWidget).toHaveBeenCalled());
    expect(f.renderWidget).toHaveBeenCalledTimes(1);
    expect(f.renderWidget).toHaveBeenCalledWith(
      'w1',
      { region: 'sul', uf: 'RS' },
      { region: 'sul', uf: 'RS' },
      undefined,
    );
    expect(useEmbedStore.getState().filterValues.region).toBe('sul');
  });

  it('a navigation-mode drill never reaches the embed (server strips it; resolver refuses locked keys)', async () => {
    const { resolveDrill } = await import('@/shared/blocks/drill');
    // Even if a rogue meta carried filter emit for a LOCKED key, the key list
    // passed by EmbedWidgetCell excludes locked defs → nothing applies.
    const action = resolveDrill(
      { mode: 'filter', emit: [{ as: 'uf' }], autoBind: true },
      { uf: 'SP' },
      ['region'], // locked `uf` is not in the applicable keys
    );
    expect(action).toBeNull();
  });
});

// ---- layout shapes: tabs + text cards ----

describe('layout shape tolerance', () => {
  /** A snapshot published AFTER tabs shipped. */
  const tabbed: EmbedDashboard = {
    ...dashboard,
    layout: {
      tabs: [
        { id: 'ov', title: 'Visão geral' },
        { id: 'det', title: 'Detalhe' },
      ],
      items: [
        { widget: 'w1', x: 0, y: 0, w: 6, h: 4, tabId: 'ov' },
        {
          kind: 'text',
          id: 'n1',
          x: 0,
          y: 4,
          w: 12,
          h: 2,
          text: '## Nota',
          variant: 'heading',
          tabId: 'ov',
        },
        {
          widget: 'w2',
          x: 0,
          y: 0,
          w: 6,
          h: 4,
          bindings: { region: { target: 'ignore' } },
          tabId: 'det',
        },
      ],
    },
    refreshIntervalS: 60,
  };

  it('renders every tab’s widgets and NO cell for a text card', async () => {
    const api = fakeApi();
    api.getDashboard.mockResolvedValue(structuredClone(tabbed));
    useEmbedStore.getState().applyInit(init()); // applyInit rebuilds the api…
    install(api); // …so the fake must be bound after it
    await useEmbedStore.getState().loadDashboard();

    // Cells exist for widgets only — a text card has nothing to fetch.
    expect(Object.keys(useEmbedStore.getState().cells).sort()).toEqual(['w1', 'w2']);
    expect(api.renderWidget).toHaveBeenCalledTimes(2);
    expect(useEmbedStore.getState().status).toBe('ready');
  });

  it('keeps the LEGACY bare item list working unchanged', async () => {
    const api = fakeApi(); // the module-level `dashboard` is the legacy shape
    useEmbedStore.getState().applyInit(init()); // applyInit rebuilds the api…
    install(api); // …so the fake must be bound after it
    await useEmbedStore.getState().loadDashboard();

    expect(Object.keys(useEmbedStore.getState().cells).sort()).toEqual(['w1', 'w2']);
    expect(useEmbedStore.getState().status).toBe('ready');
  });

  it('filters stay global: a change re-renders bound cells on every tab', async () => {
    const api = fakeApi();
    api.getDashboard.mockResolvedValue(structuredClone(tabbed));
    useEmbedStore.getState().applyInit(init()); // applyInit rebuilds the api…
    install(api); // …so the fake must be bound after it
    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w2?.status).toBe('ready'));
    api.renderWidget.mockClear();

    useEmbedStore.getState().applyFilters({ region: 'sul' });
    await vi.waitFor(() => expect(api.renderWidget).toHaveBeenCalled());

    // w1 (tab "ov") re-renders; w2 ignores the filter, whatever tab it is on.
    expect(api.renderWidget.mock.calls.map((c) => c[0])).toEqual(['w1']);
  });

  it('refreshAll re-renders every widget, and never a dead session', async () => {
    const api = fakeApi();
    api.getDashboard.mockResolvedValue(structuredClone(tabbed));
    useEmbedStore.getState().applyInit(init()); // applyInit rebuilds the api…
    install(api); // …so the fake must be bound after it
    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w2?.status).toBe('ready'));
    api.renderWidget.mockClear();

    useEmbedStore.getState().refreshAll();
    expect(api.renderWidget.mock.calls.map((c) => c[0]).sort()).toEqual(['w1', 'w2']);

    // An expired session must not keep polling.
    api.renderWidget.mockClear();
    useEmbedStore.setState({ status: 'expired' });
    useEmbedStore.getState().refreshAll();
    expect(api.renderWidget).not.toHaveBeenCalled();
  });

  it('carries the live refresh cadence through the bootstrap payload', async () => {
    const api = fakeApi();
    api.getDashboard.mockResolvedValue(structuredClone(tabbed));
    useEmbedStore.getState().applyInit(init()); // applyInit rebuilds the api…
    install(api); // …so the fake must be bound after it
    await useEmbedStore.getState().loadDashboard();

    expect(useEmbedStore.getState().dashboard?.refreshIntervalS).toBe(60);
  });
});

it('sends field selections separately, rerenders only bound cells and clears a default', async () => {
  const api = fakeApi();
  const doc = structuredClone(dashboard);
  doc.filters = [{ key: 'region', label: 'Region', type: 'text', default: 'BR' }];
  doc.layout = [
    {
      widget: 'w1',
      x: 0,
      y: 0,
      w: 6,
      h: 4,
      bindings: { region: { target: 'field', field: 'country' } },
    },
    { widget: 'w2', x: 6, y: 0, w: 6, h: 4, bindings: { region: { target: 'ignore' } } },
  ];
  api.getDashboard.mockResolvedValue(doc);
  install(api);
  useEmbedStore.setState({ dashboardUlid: 'd1' });
  await useEmbedStore.getState().loadDashboard();
  await vi.waitFor(() => expect(useEmbedStore.getState().cells.w1.status).toBe('ready'));
  expect(api.renderWidget).toHaveBeenCalledWith('w1', {}, { region: 'BR' }, undefined);
  api.renderWidget.mockClear();
  useEmbedStore.getState().applyFilters({ region: 'JP' });
  await vi.waitFor(() =>
    expect(api.renderWidget).toHaveBeenCalledWith('w1', {}, { region: 'JP' }, undefined),
  );
  expect(api.renderWidget).toHaveBeenCalledTimes(1);
  api.renderWidget.mockClear();
  useEmbedStore.getState().applyFilters({ region: '' });
  await vi.waitFor(() =>
    expect(api.renderWidget).toHaveBeenCalledWith('w1', {}, { region: '' }, undefined),
  );
  expect(useEmbedStore.getState().filterValues.region).toBe('');
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

it('refreshes active-token permissions, removes old selections and ignores a late old render', async () => {
  useEmbedStore.getState().applyInit(init());
  const api = fakeApi();
  const late = deferred<Awaited<ReturnType<typeof api.renderWidget>>>();
  api.renderWidget.mockImplementationOnce(() => late.promise);
  install(api);
  await useEmbedStore.getState().loadDashboard();
  useEmbedStore.setState({ filterValues: { region: 'sul', unknown: 'old' }, fullscreenId: 'w1' });
  const next = structuredClone(dashboard);
  next.filters = [{ key: 'region', label: 'Region', type: 'text', locked: true, default: 'norte' }];
  const bootstrap = deferred<EmbedDashboard>();
  api.getDashboard.mockImplementationOnce(() => bootstrap.promise);
  useEmbedStore.getState().applyToken('different-scope');
  expect(useEmbedStore.getState().dashboard).toBeNull();
  expect(useEmbedStore.getState().cells).toEqual({});
  expect(useEmbedStore.getState().fullscreenId).toBeNull();
  bootstrap.resolve(next);
  await vi.waitFor(() => expect(useEmbedStore.getState().cells.w1?.status).toBe('ready'));
  expect(useEmbedStore.getState().filterValues).toEqual({});
  expect(api.renderWidget).toHaveBeenCalledWith(
    'w1',
    { region: 'norte' },
    { region: 'norte' },
    undefined,
  );
  useEmbedStore.getState().applyFilters({ region: 'sul' });
  expect(useEmbedStore.getState().filterValues).toEqual({});
  // The previous credential cannot replace the newly bootstrapped cell.
  late.resolve({
    widget: { ulid: 'w1', name: 'Old credential', kind: 'sql' },
    block: structuredClone(kpiBlock),
    meta: {},
  });
  await Promise.resolve();
  expect(useEmbedStore.getState().cells.w1.name).not.toBe('Old credential');
});

it('ignores stale bootstrap success and failure across token rotations', async () => {
  useEmbedStore.getState().applyInit(init());
  const api = fakeApi();
  const old = deferred<EmbedDashboard>();
  const rejected = deferred<EmbedDashboard>();
  api.getDashboard
    .mockImplementationOnce(() => old.promise)
    .mockImplementationOnce(() => rejected.promise);
  install(api);
  const original = useEmbedStore.getState().loadDashboard();
  useEmbedStore.getState().applyToken('second');
  useEmbedStore.getState().applyToken('third');
  await vi.waitFor(() => expect(useEmbedStore.getState().status).toBe('ready'));
  old.resolve({ ...dashboard, name: 'Obsolete dashboard' });
  rejected.reject(new EmbedApiError(401, 'embed.invalid_token', 'obsolete'));
  await original;
  await Promise.resolve();
  expect(useEmbedStore.getState().dashboard?.name).toBe('Vendas');
  expect(useEmbedStore.getState().status).toBe('ready');
  expect(useEmbedStore.getState().token).toBe('third');
});

it.each(['success', 'failure'] as const)(
  'ignores old-credential render %s even when the new request key is identical',
  async (outcome) => {
    useEmbedStore.getState().applyInit(init());
    const api = fakeApi();
    const late = deferred<Awaited<ReturnType<typeof api.renderWidget>>>();
    api.renderWidget.mockImplementationOnce(() => late.promise);
    install(api);
    await useEmbedStore.getState().loadDashboard();
    const previousKey = useEmbedStore.getState().cells.w1.paramsKey;
    useEmbedStore.getState().applyToken('new-credential-same-visible-filters');
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w1?.status).toBe('ready'));
    expect(useEmbedStore.getState().cells.w1.paramsKey).toBe(previousKey);
    if (outcome === 'success')
      late.resolve({
        widget: { ulid: 'w1', name: 'Old customer', kind: 'sql' },
        block: structuredClone(kpiBlock),
        meta: {},
      });
    else late.reject(new EmbedApiError(401, 'embed.invalid_token', 'old customer'));
    await Promise.resolve();
    await Promise.resolve();
    expect(useEmbedStore.getState().cells.w1.name).toBe('Widget w1');
    expect(useEmbedStore.getState().status).toBe('ready');
  },
);

describe('filters that the page of the customer sets', () => {
  const said = (messages: OutboundInput[], type: string) => messages.filter((m) => m.type === type);
  async function opened(filters?: HostFilterValues) {
    const messages: OutboundInput[] = [];
    const api = fakeApi();
    bindBridge((message) => messages.push(message));
    useEmbedStore.getState().applyInit(init(filters ? { filters } : {}), 'https://shop.example');
    install(api);
    await useEmbedStore.getState().loadDashboard();
    await vi.waitFor(() => expect(useEmbedStore.getState().cells.w2?.status).toBe('ready'));
    api.renderWidget.mockClear();
    return { messages, api };
  }

  it('says which site shows it, and tells the site that it loaded', async () => {
    const { messages, api } = await opened();
    expect(api.getDashboard).toHaveBeenCalledWith('dash01', 'https://shop.example');
    expect(said(messages, 'embed:loaded')).toEqual([{ type: 'embed:loaded', name: 'Vendas' }]);
  });

  it('change what they reach, and nothing when they are the same', async () => {
    const { messages, api } = await opened();
    const { applyHostFilters } = useEmbedStore.getState();
    applyHostFilters({ region: 'sul' });
    await vi.waitFor(() => expect(api.renderWidget).toHaveBeenCalledTimes(1));
    expect(api.renderWidget.mock.calls[0]?.[0]).toBe('w1');
    applyHostFilters({ region: 'sul' });
    expect(api.renderWidget).toHaveBeenCalledTimes(1);
    expect(said(messages, 'embed:filter')).toHaveLength(1);

    applyHostFilters({ region: null });
    expect(useEmbedStore.getState().filterValues).toEqual({});
  });

  it('never touch what the token locks, and say so', async () => {
    const { messages } = await opened({ region: 'sul', uf: 'SP' });
    expect(useEmbedStore.getState().filterValues).toEqual({ region: 'sul' });
    useEmbedStore.getState().applyHostFilters({ uf: 'SC', nothing: 1 });
    expect(useEmbedStore.getState().filterValues).toEqual({ region: 'sul' });
    expect(said(messages, 'embed:error')).toEqual([
      expect.objectContaining({ code: 'filter.refused', message: expect.stringMatching(/uf$/) }),
      expect.objectContaining({
        code: 'filter.refused',
        message: expect.stringMatching(/uf, nothing$/),
      }),
    ]);
  });
});

describe('the numbers in the texts', () => {
  const told = (total: string) => ({ figures: { 'v.s1.total': total }, failed: {} });
  const document = {
    ...dashboard,
    layout: { tabs: [], items: [], figures: [{ key: 'v', widget: 'w9' }] },
  };

  it('are asked for with the filters, and a late answer is not taken', async () => {
    const answers: Array<(value: unknown) => void> = [];
    const api = {
      ...fakeApi(),
      getDashboard: vi.fn().mockResolvedValue(document),
      figures: vi.fn(() => new Promise((answer) => answers.push(answer))),
    };
    useEmbedStore.getState().applyInit(init());
    install(api);
    await useEmbedStore.getState().loadDashboard();
    const { tellFigures, applyFilters } = useEmbedStore.getState();
    const first = tellFigures('pt-BR');
    applyFilters({ region: 'sul' });
    const second = tellFigures('pt-BR');
    expect(api.figures).toHaveBeenLastCalledWith('dash01', {
      locale: 'pt-BR',
      filters: JSON.stringify({ region: 'sul', uf: 'RS' }),
    });
    answers[1](told('9'));
    await second;
    answers[0](told('30'));
    await first;
    expect(useEmbedStore.getState().figures).toEqual({ 'v.s1.total': '9' });
  });

  it('are not asked for when no text has one', async () => {
    const api = { ...fakeApi(), figures: vi.fn() };
    useEmbedStore.getState().applyInit(init());
    install(api);
    await useEmbedStore.getState().loadDashboard();
    await useEmbedStore.getState().tellFigures('en');
    expect(api.figures).not.toHaveBeenCalled();
    expect(useEmbedStore.getState().figures).toEqual({});
  });
});
