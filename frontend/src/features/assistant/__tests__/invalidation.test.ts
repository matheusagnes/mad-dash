import type { QueryClient } from '@tanstack/react-query';
import { describe, expect, it, vi } from 'vitest';
import {
  applyToolInvalidations,
  extractUlid,
  invalidationsFor,
  isDeletingTool,
  isMutatingTool,
  resourcesOf,
} from '../invalidation';

const ULID = '01JZ0000000000000000000001';

/** Minimal QueryClient stand-in — only invalidateQueries is exercised. */
function fakeClient() {
  const invalidateQueries = vi.fn();
  return { client: { invalidateQueries } as unknown as QueryClient, invalidateQueries };
}

const keysOf = (targets: { queryKey: readonly unknown[] }[]) => targets.map((t) => t.queryKey);

describe('resource matching', () => {
  it('maps snake_case tool names onto resources', () => {
    expect(resourcesOf('create_widget')).toEqual(['widget']);
    expect(resourcesOf('update_dashboard_doc')).toEqual(['dashboard']);
    expect(resourcesOf('create_data_source')).toEqual(['datasource']);
    expect(resourcesOf('probe_dataset_sql')).toEqual(['dataset']);
    expect(resourcesOf('CreateDataset')).toEqual(['dataset']);
  });

  it('returns every resource a tool touches', () => {
    expect(resourcesOf('add_widget_to_dashboard')).toEqual(['widget', 'dashboard']);
  });

  it('returns nothing for an unrelated tool', () => {
    expect(resourcesOf('search_docs')).toEqual([]);
  });

  it('separates write verbs from reads', () => {
    expect(isMutatingTool('create_widget')).toBe(true);
    expect(isMutatingTool('delete_data_source')).toBe(true);
    expect(isMutatingTool('update_dashboard_doc')).toBe(true);
    expect(isMutatingTool('list_widgets')).toBe(false);
    expect(isMutatingTool('get_dataset')).toBe(false);
    expect(isMutatingTool('preview_widget')).toBe(false);
  });

  it('singles out the destructive verbs', () => {
    expect(isDeletingTool('delete_widget')).toBe(true);
    expect(isDeletingTool('remove_widget')).toBe(true);
    expect(isDeletingTool('update_widget')).toBe(false);
    expect(isDeletingTool('list_widgets')).toBe(false);
  });
});

describe('invalidationsFor', () => {
  it('invalidates nothing for read-only tools', () => {
    expect(invalidationsFor('list_widgets', ULID)).toEqual([]);
    expect(invalidationsFor('get_dashboard', ULID)).toEqual([]);
  });

  it('covers widget lists, the library and the render prefix', () => {
    expect(keysOf(invalidationsFor('create_widget', ULID))).toEqual([
      ['widgets', 'list'],
      ['widgets', 'library'],
      ['widgets', 'detail', ULID],
      ['widgets', ULID, 'render'],
    ]);
  });

  // Deleting a widget prunes it from every dashboard DRAFT server-side
  // (WidgetWriter::delete), so cached dashboard documents/summaries are stale
  // — and the tool payload never says which ones.
  it('also invalidates the whole dashboards prefix when a widget is deleted', () => {
    expect(keysOf(invalidationsFor('delete_widget', ULID))).toEqual([
      ['widgets', 'list'],
      ['widgets', 'library'],
      ['widgets', 'detail', ULID],
      ['widgets', ULID, 'render'],
      ['dashboards'],
    ]);
  });

  it('leaves the dashboards prefix alone for non-destructive widget writes', () => {
    expect(keysOf(invalidationsFor('update_widget', ULID))).not.toContainEqual(['dashboards']);
    expect(keysOf(invalidationsFor('create_widget', ULID))).not.toContainEqual(['dashboards']);
  });

  it('drops the ulid-scoped widget keys when no ulid could be resolved', () => {
    expect(keysOf(invalidationsFor('create_widget', null))).toEqual([
      ['widgets', 'list'],
      ['widgets', 'library'],
    ]);
  });

  it('invalidates the dashboard list plus the exact view/draft documents', () => {
    const targets = invalidationsFor('update_dashboard_doc', ULID);
    expect(keysOf(targets)).toEqual([
      ['dashboards', 'list'],
      ['dashboards', ULID],
      ['dashboards', ULID, 'draft'],
    ]);
    // `['dashboards', ULID]` is a PREFIX of draft/versions/share — it must be
    // exact or a dashboard write would blow away unrelated caches.
    expect(targets[1].exact).toBe(true);
    expect(targets[2].exact).toBe(true);
  });

  it('invalidates dataset list + detail', () => {
    expect(keysOf(invalidationsFor('update_dataset', ULID))).toEqual([
      ['datasets', 'list'],
      ['datasets', 'detail', ULID],
    ]);
  });

  it('invalidates datasource list, detail and schema', () => {
    expect(keysOf(invalidationsFor('create_data_source', ULID))).toEqual([
      ['datasources', 'list'],
      ['datasources', 'detail', ULID],
      ['datasources', 'schema', ULID],
    ]);
  });

  it('combines resources for a multi-resource tool', () => {
    const keys = keysOf(invalidationsFor('add_widget_to_dashboard', ULID));
    expect(keys).toContainEqual(['widgets', 'list']);
    expect(keys).toContainEqual(['dashboards', ULID, 'draft']);
  });
});

describe('extractUlid', () => {
  it('reads a top-level ulid', () => {
    expect(extractUlid({ ulid: ULID })).toBe(ULID);
  });

  it('digs through a nested envelope', () => {
    expect(extractUlid({ data: { widget: { ulid: ULID, name: 'x' } } })).toBe(ULID);
  });

  it('accepts an `id` shaped like a ulid', () => {
    expect(extractUlid({ id: ULID })).toBe(ULID);
  });

  it('rejects non-ulid identifiers', () => {
    expect(extractUlid({ id: 42, ulid: 'nope' })).toBeNull();
    expect(extractUlid(null)).toBeNull();
    expect(extractUlid('plain string')).toBeNull();
  });
});

describe('applyToolInvalidations', () => {
  it('invalidates every mapped key with the resolved ulid', () => {
    const { client, invalidateQueries } = fakeClient();
    const result = applyToolInvalidations(client, 'create_widget', { ulid: ULID });

    expect(result.ulid).toBe(ULID);
    expect(invalidateQueries).toHaveBeenCalledTimes(4);
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['widgets', ULID, 'render'],
      exact: undefined,
    });
  });

  it('falls back to the tool INPUT for the ulid (deletes return no body)', () => {
    const { client, invalidateQueries } = fakeClient();
    const result = applyToolInvalidations(client, 'delete_widget', { deleted: true }, { ulid: ULID });

    expect(result.ulid).toBe(ULID);
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['widgets', 'detail', ULID],
      exact: undefined,
    });
  });

  it('does nothing for a read-only tool', () => {
    const { client, invalidateQueries } = fakeClient();
    applyToolInvalidations(client, 'list_dashboards', [{ ulid: ULID }]);
    expect(invalidateQueries).not.toHaveBeenCalled();
  });
});
