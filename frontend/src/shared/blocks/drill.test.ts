// Drill contract helpers: meta narrowing, hit extraction per block shape and
// the per-mode action resolution (incl. the v1 security rule: filter mode
// only ever touches EXISTING dashboard filter keys).
import { describe, expect, it } from 'vitest';
import {
  chartHit,
  drillMetaOf,
  filterDrillForKeys,
  parseDrillLanding,
  pivotHit,
  resolveDrill,
  tableRowHit,
  type DrillMeta,
} from './drill';
import type { BarBlock, Block, LineBlock, PivotBlock, TableBlock } from './types';

const barBlock: BarBlock = {
  type: 'bar',
  data: [
    { label: 'BR', value: 200.5, k: { country: 'BR' } },
    { label: 'DE', value: 99.9, k: { country: 'DE', bucket: 7 } },
    { label: 'JP', value: 300.75 }, // no k (all raw values were null)
  ],
};

const lineBlock: LineBlock = {
  type: 'line',
  xLabels: ['2025-01', '2025-02'],
  series: [{ name: 'Revenue', color: '#111', points: [10, 20] }],
  k: [{ month: '2025-01' }, { month: '2025-02' }],
};

const tableBlock: TableBlock = {
  type: 'table',
  columns: [{ key: 'country', label: 'Country' }],
  rows: [{ country: 'BR' }, { country: 'DE' }],
  k: [{ country: 'BR' }, {}],
};

const pivotBlock: PivotBlock = {
  type: 'pivot',
  rowFields: ['Country', 'Status'],
  colFields: ['Quarter'],
  rowHeaders: [
    ['BR', 'paid'],
    ['∅', 'pending'],
  ],
  colHeaders: [['2025-Q1']],
  measures: [{ key: 'revenue', label: 'Revenue' }],
  cells: [[1], [2]],
  kRowKeys: ['country', null], // Status is outside the emit plan
  kColKeys: ['quarter'],
};

const filterMeta: DrillMeta = {
  mode: 'filter',
  emit: [{ as: 'country' }, { as: 'bucket' }],
  autoBind: true,
};

describe('drillMetaOf', () => {
  it('narrows a wire meta.drill and rejects garbage', () => {
    expect(
      drillMetaOf({ drill: { mode: 'filter', emit: [{ as: 'country' }], autoBind: true } }),
    ).toEqual({ mode: 'filter', emit: [{ as: 'country' }], autoBind: true });
    expect(drillMetaOf(undefined)).toBeNull();
    expect(drillMetaOf({})).toBeNull();
    expect(drillMetaOf({ drill: { mode: 'teleport', emit: [{ as: 'x' }] } })).toBeNull();
    expect(drillMetaOf({ drill: { mode: 'filter', emit: [] } })).toBeNull();
  });

  it('keeps dashboard/url extras', () => {
    const meta = drillMetaOf({
      drill: {
        mode: 'dashboard',
        emit: [{ as: 'country' }],
        autoBind: false,
        href: '/dashboards/abc',
        params: { country: '{{country}}', junk: 42 },
      },
    });
    expect(meta?.href).toBe('/dashboards/abc');
    expect(meta?.params).toEqual({ country: '{{country}}' }); // non-string dropped
  });
});

describe('hit extraction', () => {
  it('chartHit reads per-item k (bar) and stringifies raw values', () => {
    expect(chartHit(barBlock, { dataIndex: 0 })).toEqual({ country: 'BR' });
    expect(chartHit(barBlock, { dataIndex: 1 })).toEqual({ country: 'DE', bucket: '7' });
    expect(chartHit(barBlock, { dataIndex: 2 })).toBeNull();
  });

  it('chartHit reads the block-level k list (line/area/bars)', () => {
    expect(chartHit(lineBlock, { dataIndex: 1 })).toEqual({ month: '2025-02' });
    expect(chartHit({ ...lineBlock, k: undefined }, { dataIndex: 0 })).toBeNull();
  });

  it('tableRowHit reads the row-aligned k list', () => {
    expect(tableRowHit(tableBlock, 0)).toEqual({ country: 'BR' });
    expect(tableRowHit(tableBlock, 1)).toBeNull(); // empty record → nothing to apply
  });

  it('pivotHit pairs path values with per-depth key names', () => {
    expect(pivotHit(pivotBlock, { rowPath: ['BR', 'paid'], colPath: ['2025-Q1'] })).toEqual({
      country: 'BR',
      quarter: '2025-Q1',
    });
  });

  it('pivotHit handles subtotal prefix paths and the null sentinel', () => {
    // Subtotal cell: prefix path → only the covered depth emits.
    expect(pivotHit(pivotBlock, { rowPath: ['BR'], colPath: [] })).toEqual({ country: 'BR' });
    // '∅' marks a NULL raw value — never emitted as a filter value.
    expect(pivotHit(pivotBlock, { rowPath: ['∅', 'pending'], colPath: [] })).toBeNull();
  });
});

describe('resolveDrill — filter mode', () => {
  it('applies ONLY keys that are existing dashboard filters', () => {
    const action = resolveDrill(filterMeta, { country: 'BR', bucket: '7' }, ['country']);
    expect(action).toEqual({ kind: 'filter', entries: [['country', 'BR']] });
  });

  it('returns null when no emitted key is a dashboard filter', () => {
    expect(resolveDrill(filterMeta, { country: 'BR' }, ['status'])).toBeNull();
    expect(resolveDrill(filterMeta, { country: 'BR' }, [])).toBeNull();
  });
});

describe('resolveDrill — dashboard mode', () => {
  const meta: DrillMeta = {
    mode: 'dashboard',
    emit: [{ as: 'country' }],
    autoBind: false,
    href: '/dashboards/target01',
    params: { pais: '{{country}}', fixed: 'BR-only' },
  };

  it('substitutes templates and lands via ?filters=', () => {
    const action = resolveDrill(meta, { country: 'BR' }, []);
    expect(action).toEqual({
      kind: 'navigate',
      href: `/dashboards/target01?filters=${encodeURIComponent(
        JSON.stringify({ pais: 'BR', fixed: 'BR-only' }),
      )}`,
      newTab: false,
    });
  });

  it('drops params whose tokens are missing from the hit', () => {
    const action = resolveDrill(meta, {}, []);
    expect(action?.kind).toBe('navigate');
    if (action?.kind !== 'navigate') return;
    expect(action.href).toBe(
      `/dashboards/target01?filters=${encodeURIComponent(JSON.stringify({ fixed: 'BR-only' }))}`,
    );
  });

  it('returns null without a validated href', () => {
    expect(resolveDrill({ ...meta, href: undefined }, { country: 'BR' }, [])).toBeNull();
  });
});

describe('resolveDrill — url mode', () => {
  it('URL-encodes substituted values and honors newTab', () => {
    const meta: DrillMeta = {
      mode: 'url',
      emit: [{ as: 'country' }],
      autoBind: false,
      urlTemplate: 'https://example.com/?c={{country}}',
      newTab: true,
    };
    expect(resolveDrill(meta, { country: 'a b/c' }, [])).toEqual({
      kind: 'navigate',
      href: 'https://example.com/?c=a%20b%2Fc',
      newTab: true,
    });
  });

  it('refuses non-http templates (defense in depth, server validates too)', () => {
    const meta: DrillMeta = {
      mode: 'url',
      emit: [{ as: 'x' }],
      autoBind: false,
      urlTemplate: 'javascript:alert(1)',
    };
    expect(resolveDrill(meta, { x: '1' }, [])).toBeNull();
  });
});

describe('parseDrillLanding', () => {
  it('parses the JSON object and drops non-string values', () => {
    expect(parseDrillLanding(JSON.stringify({ country: 'BR', junk: 1 }))).toEqual({
      country: 'BR',
    });
    expect(parseDrillLanding('not json')).toEqual({});
    expect(parseDrillLanding(null)).toEqual({});
  });
});

it('offers external drill controls only for a filter emitted into an adjustable key', () => {
  expect(filterDrillForKeys(filterMeta, ['country'])).toBe(filterMeta);
  expect(filterDrillForKeys(filterMeta, ['not_emitted'])).toBeNull();
  expect(filterDrillForKeys(filterMeta, [])).toBeNull();
  expect(filterDrillForKeys(null, ['country'])).toBeNull();
  expect(
    filterDrillForKeys({ ...filterMeta, mode: 'url', urlTemplate: 'https://example.test' }, [
      'country',
    ]),
  ).toBeNull();
  expect(
    filterDrillForKeys({ ...filterMeta, mode: 'dashboard', href: '/dashboards/d1' }, ['country']),
  ).toBeNull();
});

it('reads what each column of a table does, and leaves a visitor only the filters', () => {
  const raw = {
    mode: 'none',
    emit: [],
    columns: {
      site: { mode: 'url', emit: [{ as: 'country' }], urlTemplate: 'https://a.test/{{country}}' },
      total: { mode: 'filter', emit: [{ as: 'country' }] },
      odd: { mode: 'other', emit: [{ as: 'country' }] },
    },
  };
  const drill = drillMetaOf({ drill: raw })!;
  expect(Object.keys(drill.columns!)).toEqual(['site', 'total']);
  expect(resolveDrill(drill, { country: 'BR' }, ['country'])).toBeNull();
  expect(Object.keys(filterDrillForKeys(drill, ['country'])!.columns!)).toEqual(['total']);
  expect(filterDrillForKeys(drill, ['other'])).toBeNull();
  expect(drillMetaOf({ drill: { mode: 'none', emit: [] } })).toBeNull();
});

it('does not take what tells points apart for the values of a click', () => {
  const block: Block = {
    type: 'bar',
    data: [{ label: 'BR', value: 1, k: { country: 'BR', '@0': 'BR', '#': 'revenue' } }],
  };
  expect(chartHit(block, { dataIndex: 0 })).toEqual({ country: 'BR' });
});
