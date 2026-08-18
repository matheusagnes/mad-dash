// Shared fixtures for dashboards jsdom suites (M3 publish/versions/embed).
import type {
  Dashboard,
  DashboardFilterDef,
  DashboardVersionSnapshot,
  DashboardVersionSummary,
  LayoutItem,
  WidgetSummary,
} from '../types';

export const DASH_ULID = '01J0DASH00000000000000DASH';

export const layoutItem = (widget: string, over: Partial<LayoutItem> = {}): LayoutItem => ({
  widget,
  x: 0,
  y: 0,
  w: 6,
  h: 4,
  ...over,
});

export const filterDef = (
  key: string,
  over: Partial<DashboardFilterDef> = {},
): DashboardFilterDef => ({
  key,
  label: key,
  type: 'text',
  ...over,
});

export function makeDashboard(over: Partial<Dashboard> = {}): Dashboard {
  return {
    ulid: DASH_ULID,
    name: 'Painel de Vendas',
    slug: 'painel-de-vendas',
    description: null,
    layout: [],
    filters: [],
    publishedAt: null,
    publishedVersion: null,
    draftUpdatedAt: '2026-08-15T12:00:00Z',
    createdAt: '2026-08-01T12:00:00Z',
    updatedAt: '2026-08-15T12:00:00Z',
    ...over,
  };
}

export function makeVersion(over: Partial<DashboardVersionSummary> = {}): DashboardVersionSummary {
  return {
    ulid: `01J0VER00000000000000000${String(over.version ?? 1).padStart(2, '0')}`,
    version: 1,
    source: 'publish',
    notes: null,
    createdBy: { name: 'Ana' },
    createdAt: '2026-08-10T12:00:00Z',
    current: false,
    ...over,
  };
}

export function makeSnapshot(
  over: Partial<DashboardVersionSnapshot> = {},
): DashboardVersionSnapshot {
  return {
    version: 1,
    layout: [],
    filters: [],
    widgets: [],
    createdAt: '2026-08-10T12:00:00Z',
    ...over,
  };
}

/**
 * The WIRE payload of GET /dashboards/{ulid}/versions/{n}: the version row
 * with the frozen document nested under `snapshot`, whose `widgets` is a
 * ulid-KEYED MAP (DashboardVersion::toDetailArray + VersionSnapshotter).
 * dashboardsApi.version flattens it back into a DashboardVersionSnapshot —
 * handlers must serve this shape or the mapping is not exercised at all.
 */
export function versionDetailPayload(snapshot: DashboardVersionSnapshot) {
  return {
    ...makeVersion({ version: snapshot.version, createdAt: snapshot.createdAt ?? null }),
    snapshot: {
      schema: 1,
      dashboard: { name: 'Painel de Vendas', description: null },
      layout: snapshot.layout,
      filters: snapshot.filters,
      widgets: Object.fromEntries(
        snapshot.widgets.map((widget) => [widget.ulid, { name: widget.name, kind: widget.kind }]),
      ),
      datasets: {},
      dataSources: {},
    },
  };
}

export function makeWidgetSummary(over: Partial<WidgetSummary> = {}): WidgetSummary {
  return {
    ulid: '01J0WID0000000000000000001',
    name: 'Vendas',
    kind: 'sql',
    description: null,
    ...over,
  };
}
