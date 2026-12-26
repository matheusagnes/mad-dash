// Public-page store tests (node): token extraction from the URL, the
// filter → re-render pruning (only cells whose resolved params changed), and
// the 404 → terminal "gone" funnel that a revoked link produces.
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { isTimeline, PublicApi, PublicApiError, tokenFromLocation } from './api';
import { bindApi, usePublicStore } from './store';
import type { PublicDashboard } from './types';

// The address of the page, which a dashboard may be set up by.
vi.stubGlobal('window', { location: { search: '' } });

const TOKEN = 'a'.repeat(64);

const dashboard: PublicDashboard = {
  name: 'Vendas',
  version: 3,
  layout: [
    { widget: 'w1', x: 0, y: 0, w: 6, h: 4 },
    { widget: 'w2', x: 6, y: 0, w: 6, h: 4, bindings: { region: { target: 'ignore' } } },
  ],
  filters: [
    { key: 'region', label: 'Region', type: 'select', options: [{ value: 'sul', label: 'Sul' }] },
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
    visited: vi.fn().mockResolvedValue(undefined),
    unlock: vi.fn().mockResolvedValue(undefined),
  };
}
type Fake = ReturnType<typeof fakeApi>;
const install = (f: Fake) => bindApi(f as unknown as PublicApi);

beforeEach(() => {
  usePublicStore.setState({
    status: 'loading',
    token: '',
    dashboard: null,
    cells: {},
    filterValues: {},
    fullscreenId: null,
    error: null,
  });
  bindApi(null);
});

describe('tokenFromLocation', () => {
  it('accepts exactly the 64-hex shape the backend mints', () => {
    expect(tokenFromLocation(`/p/${TOKEN}`)).toBe(TOKEN);
    expect(tokenFromLocation(`/p/${TOKEN}/`)).toBe(TOKEN);
    // Case is normalized, so a link pasted from a title-cased source works.
    expect(tokenFromLocation(`/p/${'A'.repeat(64)}`)).toBe(TOKEN);
  });

  it('reads the address of a timeline too', () => {
    expect(tokenFromLocation(`/p/timeline/${TOKEN}`)).toBe(TOKEN);
    expect(isTimeline(`/p/timeline/${TOKEN}`)).toBe(true);
    expect(isTimeline(`/p/${TOKEN}`)).toBe(false);
  });

  it('rejects everything else instead of forwarding it to the server', () => {
    expect(tokenFromLocation('/p/short')).toBe('');
    expect(tokenFromLocation(`/p/${'z'.repeat(64)}`)).toBe(''); // not hex
    expect(tokenFromLocation(`/p/${TOKEN}/extra`)).toBe('');
    expect(tokenFromLocation(`/p/other/${TOKEN}`)).toBe('');
    expect(tokenFromLocation('/')).toBe('');
    expect(tokenFromLocation(`/embed/${TOKEN}`)).toBe('');
  });
});

describe('boot', () => {
  it('a malformed URL is "gone" without ever hitting the network', async () => {
    const api = fakeApi();
    install(api);

    const store = usePublicStore.getState();
    // Bound first, so a token-less start has something to (fail to) use.
    install(api);
    store.start('/api/public/v1', tokenFromLocation('/p/nope'));
    await store.loadDashboard();

    expect(usePublicStore.getState().status).toBe('gone');
    expect(api.getDashboard).not.toHaveBeenCalled();
  });

  it('loads the snapshot and renders one cell per widget item', async () => {
    const api = fakeApi();
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);

    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w2?.status).toBe('ready'));

    const state = usePublicStore.getState();
    expect(state.status).toBe('ready');
    expect(state.dashboard?.version).toBe(3);
    expect(Object.keys(state.cells).sort()).toEqual(['w1', 'w2']);
    expect(api.renderWidget).toHaveBeenCalledTimes(2);
  });
});

describe('filters', () => {
  it('re-renders only the cells whose resolved params changed', async () => {
    const api = fakeApi();
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);
    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w2?.status).toBe('ready'));
    api.renderWidget.mockClear();

    usePublicStore.getState().applyFilters({ region: 'sul' });
    await vi.waitFor(() => expect(api.renderWidget).toHaveBeenCalled());

    // w2 ignores `region` (binding target 'ignore'), so its params key is
    // unchanged and it must NOT be re-queried.
    expect(api.renderWidget).toHaveBeenCalledTimes(1);
    expect(api.renderWidget).toHaveBeenCalledWith(
      'w1',
      { region: 'sul' },
      { region: 'sul' },
      undefined,
    );
  });

  it('ignores a key the published snapshot does not declare', async () => {
    const api = fakeApi();
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);
    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w2?.status).toBe('ready'));
    api.renderWidget.mockClear();

    usePublicStore.getState().applyFilters({ secret: 'x' });

    expect(usePublicStore.getState().filterValues).toEqual({});
    expect(api.renderWidget).not.toHaveBeenCalled();
  });
});

describe('a revoked link', () => {
  it('is terminal when the document 404s', async () => {
    const api = fakeApi();
    api.getDashboard.mockRejectedValue(new PublicApiError(404, 'resource.not_found', 'Not found'));
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);

    await usePublicStore.getState().loadDashboard();

    expect(usePublicStore.getState().status).toBe('gone');
    expect(usePublicStore.getState().error?.code).toBe('resource.not_found');
  });

  it('takes the whole page down when a CELL 404s mid-session', async () => {
    const api = fakeApi();
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);
    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w1?.status).toBe('ready'));

    api.renderWidget.mockRejectedValue(new PublicApiError(404, 'resource.not_found', 'Not found'));
    await usePublicStore.getState().renderCell('w1');

    // One dead cell over a live-looking page would be a lie about the rest.
    expect(usePublicStore.getState().status).toBe('gone');
  });

  it('leaves a per-widget failure on that widget alone', async () => {
    const api = fakeApi();
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);
    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w1?.status).toBe('ready'));

    api.renderWidget.mockRejectedValue(new PublicApiError(422, 'query.failed', 'Boom'));
    await usePublicStore.getState().renderCell('w1');

    const state = usePublicStore.getState();
    expect(state.status).toBe('ready');
    expect(state.cells.w1.status).toBe('error');
    expect(state.cells.w2.status).toBe('ready');
  });

  it('does not poll once the link is gone', async () => {
    const api = fakeApi();
    usePublicStore.getState().start('/api/public/v1', TOKEN);
    install(api);
    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w2?.status).toBe('ready'));

    usePublicStore.setState({ status: 'gone' });
    api.renderWidget.mockClear();
    usePublicStore.getState().refreshAll();

    expect(api.renderWidget).not.toHaveBeenCalled();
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
  usePublicStore.setState({ token: TOKEN });
  await usePublicStore.getState().loadDashboard();
  await vi.waitFor(() => expect(usePublicStore.getState().cells.w1.status).toBe('ready'));
  expect(api.renderWidget).toHaveBeenCalledWith('w1', {}, { region: 'BR' }, undefined);
  api.renderWidget.mockClear();
  usePublicStore.getState().applyFilters({ region: 'JP' });
  await vi.waitFor(() =>
    expect(api.renderWidget).toHaveBeenCalledWith('w1', {}, { region: 'JP' }, undefined),
  );
  expect(api.renderWidget).toHaveBeenCalledTimes(1);
  api.renderWidget.mockClear();
  usePublicStore.getState().applyFilters({ region: '' });
  await vi.waitFor(() =>
    expect(api.renderWidget).toHaveBeenCalledWith('w1', {}, { region: '' }, undefined),
  );
  expect(usePublicStore.getState().filterValues.region).toBe('');
});

it('reads a table by pages, and starts again when the filters change', async () => {
  const api = {
    ...fakeApi(),
    summarize: vi.fn().mockResolvedValue({ rows: 3 }),
  };
  const table = { page: 1, size: 100, more: true, rows: null, columns: [] };
  const sort = { column: 'a', dir: 'desc' as const };
  api.renderWidget.mockImplementation((ulid: string) =>
    Promise.resolve({
      widget: { ulid, name: ulid, kind: 'sql' },
      block: { type: 'table', columns: [], rows: [] },
      meta: { table },
    }),
  );
  install(api);
  await usePublicStore.getState().loadDashboard();
  usePublicStore.getState().readTable('w1', { page: 4, sort });
  await vi.waitFor(() => expect(usePublicStore.getState().cells.w1.status).toBe('ready'));
  const { filterValues } = usePublicStore.getState();
  const params = api.renderWidget.mock.lastCall![1];
  expect(api.renderWidget).toHaveBeenLastCalledWith('w1', params, expect.anything(), {
    page: 4,
    sort,
  });
  await usePublicStore.getState().summarize('w1', 'a');
  expect(api.summarize).toHaveBeenCalledWith('w1', 'a', params, expect.anything(), {
    page: 4,
    sort,
  });

  expect(filterValues).toEqual({});
  usePublicStore.getState().applyFilters({ region: 'sul' });
  await vi.waitFor(() => expect(usePublicStore.getState().cells.w1.status).toBe('ready'));
  expect(usePublicStore.getState().cells.w1.reading).toEqual({ sort });

  const asking = { ...api, askPdf: vi.fn().mockRejectedValue(new Error('busy')) };
  install(asking);
  const { signal } = new AbortController();
  await expect(usePublicStore.getState().pdf('en', () => {}, signal)).rejects.toThrow('busy');
  expect(asking.askPdf).toHaveBeenCalledWith(
    { filters: { region: 'sul' }, sorts: { w1: sort } },
    'en',
  );
  install(api);

  // What was refused is not asked again.
  api.renderWidget.mockRejectedValueOnce(new PublicApiError(422, 'dataset.unknown_field', 'No'));
  usePublicStore.getState().readTable('w1', { sort: { column: 'b', dir: 'asc' } });
  await vi.waitFor(() => expect(usePublicStore.getState().cells.w1.status).toBe('error'));
  expect(usePublicStore.getState().cells.w1.reading).toBeUndefined();
});

describe('a link with a password', () => {
  const locked = () =>
    new PublicApiError(401, 'link.password_required', 'This link has a password.');

  it('asks for it, shows nothing until it is right, and then opens', async () => {
    const api = fakeApi();
    api.getDashboard.mockRejectedValueOnce(locked());
    install(api);
    usePublicStore.setState({ token: TOKEN });
    await usePublicStore.getState().loadDashboard();
    expect(usePublicStore.getState()).toMatchObject({ status: 'locked', dashboard: null });
    expect(api.visited).not.toHaveBeenCalled();

    api.unlock.mockRejectedValueOnce(new PublicApiError(422, 'link.password_wrong', 'Wrong.'));
    await expect(usePublicStore.getState().unlock('no')).rejects.toThrow();
    expect(usePublicStore.getState().status).toBe('locked');

    await usePublicStore.getState().unlock('yes');
    expect(usePublicStore.getState().status).toBe('ready');
  });

  it('closes the whole page when the password changes while it is open', async () => {
    const api = fakeApi();
    install(api);
    usePublicStore.setState({ token: TOKEN });
    await usePublicStore.getState().loadDashboard();
    await vi.waitFor(() => expect(usePublicStore.getState().cells.w2?.status).toBe('ready'));
    api.renderWidget.mockRejectedValue(locked());
    await usePublicStore.getState().renderCell('w1');
    await vi.waitFor(() => expect(usePublicStore.getState().status).toBe('locked'));
  });
});
