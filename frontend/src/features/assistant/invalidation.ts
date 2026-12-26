/**
 * Cache invalidation driven by assistant tool results.
 *
 * The agent mutates the SAME resources the studio screens read, so every
 * successful write tool has to be reflected in the TanStack cache — otherwise
 * a widget the assistant just created stays invisible until a manual reload.
 *
 * Matching is done on RESOURCE SUBSTRINGS of the snake_case tool name rather
 * than on an exhaustive tool list: the backend tool set will keep growing
 * (`create_widget`, `update_dashboard`, `rename_data_source`…) and a map
 * that has to be edited per tool would silently rot. A tool can touch more
 * than one resource (`add_widget_to_dashboard`) — every match contributes.
 *
 * Read-only tools (`list_*`, `get_*`, `preview_*`, `probe_*`, `test_*`) are
 * skipped: invalidating on a read would refetch the very data the agent is
 * inspecting for no benefit.
 *
 * This module is deliberately free of React, i18n and store imports so the
 * mapping stays a pure, node-testable function. The dashboard-editor side
 * effects live in `editor-sync.ts`.
 */
import type { QueryClient } from '@tanstack/react-query';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { widgetKeys } from '@/features/widgets/queries';

export type AssistantResource = 'datasource' | 'dataset' | 'widget' | 'dashboard';

export interface InvalidationTarget {
  queryKey: readonly unknown[];
  exact?: boolean;
}

/** Verbs that mean "the server state changed". Everything else is a read. */
const MUTATING = [
  'create',
  'duplicate',
  'update',
  'delete',
  'remove',
  'destroy',
  'add',
  'set',
  'rename',
  'move',
  'publish',
  'rollback',
  'save',
  'attach',
  'detach',
  'share',
  'revoke',
];

/** `create_data_source` → `createdatasource` (separator-insensitive matching). */
function normalize(toolName: string): string {
  return toolName.toLowerCase().replace(/[^a-z]/g, '');
}

/** The destructive subset of MUTATING — deletes have wider blast radius. */
const DELETING = ['delete', 'remove', 'destroy'];

export function isMutatingTool(toolName: string): boolean {
  const flat = normalize(toolName);
  return MUTATING.some((verb) => flat.startsWith(verb));
}

export function isDeletingTool(toolName: string): boolean {
  const flat = normalize(toolName);
  return DELETING.some((verb) => flat.startsWith(verb));
}

/** Every resource the tool name mentions (order-independent). */
export function resourcesOf(toolName: string): AssistantResource[] {
  const flat = normalize(toolName);
  const found: AssistantResource[] = [];
  if (flat.includes('datasource')) found.push('datasource');
  // "dataset" never contains "datasource", so the two are unambiguous.
  if (flat.includes('dataset')) found.push('dataset');
  if (flat.includes('widget')) found.push('widget');
  // Links and embed tokens are always of a dashboard.
  if (/dashboard|publiclink|embedtoken/.test(flat)) found.push('dashboard');
  return found;
}

/**
 * Query keys to invalidate for one resource (ulid-scoped keys when known).
 * `deleting` widens the set where a deletion has server-side side effects
 * beyond the resource itself.
 */
export function targetsFor(
  resource: AssistantResource,
  ulid: string | null,
  deleting = false,
): InvalidationTarget[] {
  switch (resource) {
    case 'datasource': {
      const targets: InvalidationTarget[] = [{ queryKey: datasourceKeys.list() }];
      if (ulid !== null) {
        targets.push({ queryKey: datasourceKeys.detail(ulid) });
        targets.push({ queryKey: datasourceKeys.schema(ulid) });
      }
      return targets;
    }
    case 'dataset': {
      const targets: InvalidationTarget[] = [{ queryKey: datasetKeys.lists() }];
      if (ulid !== null) targets.push({ queryKey: datasetKeys.detail(ulid) });
      return targets;
    }
    case 'widget': {
      const targets: InvalidationTarget[] = [
        { queryKey: widgetKeys.lists() },
        // AddWidgetModal's library list (dashboards/queries owns that key).
        { queryKey: ['widgets', 'library'] },
      ];
      if (ulid !== null) {
        targets.push({ queryKey: widgetKeys.detail(ulid) });
        // Prefix: every params/dashboard/mode variant of this widget's render.
        targets.push({ queryKey: ['widgets', ulid, 'render'] });
      }
      if (deleting) {
        // Deleting a widget prunes it from every dashboard DRAFT layout
        // server-side (backend/boards), so documents, summaries and
        // version lists may all have moved. We cannot know WHICH dashboards
        // changed from the tool payload — invalidate the whole prefix.
        targets.push({ queryKey: dashboardKeys.all });
      }
      return targets;
    }
    case 'dashboard': {
      const targets: InvalidationTarget[] = [
        // Every list variant: the search term AND the collection filter are
        // part of the key, so only the shared prefix invalidates them all.
        { queryKey: dashboardKeys.lists(), exact: false },
      ];
      if (ulid !== null) {
        // `one(ulid)` is a PREFIX of draft/versions/share — exact, or a
        // dashboard write would nuke unrelated caches.
        targets.push({ queryKey: dashboardKeys.one(ulid), exact: true });
        targets.push({ queryKey: dashboardKeys.draft(ulid), exact: true });
      }
      return targets;
    }
  }
}

/** Full target list for one tool result (empty for read-only tools). */
export function invalidationsFor(toolName: string, ulid: string | null): InvalidationTarget[] {
  if (!isMutatingTool(toolName)) return [];
  const deleting = isDeletingTool(toolName);
  return resourcesOf(toolName).flatMap((resource) => targetsFor(resource, ulid, deleting));
}

const ULID_RE = /^[0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{26}$/;

/**
 * Digs the affected record's ulid out of a tool payload. Shapes vary per tool
 * (`{ulid}`, `{data:{ulid}}`, `{widget:{ulid}}`, `{id}`…), so this walks the
 * object looking for the first ulid-shaped `ulid`/`id` value.
 */
export function extractUlid(payload: unknown, depth = 0): string | null {
  if (typeof payload === 'string') return ULID_RE.test(payload) ? payload : null;
  if (payload === null || typeof payload !== 'object' || depth > 3) return null;

  if (Array.isArray(payload)) {
    for (const item of payload) {
      const found = extractUlid(item, depth + 1);
      if (found !== null) return found;
    }
    return null;
  }

  const bag = payload as Record<string, unknown>;
  for (const key of [
    'ulid',
    'id',
    'dashboardUlid',
    'widgetUlid',
    'datasetUlid',
    'dataSourceUlid',
  ]) {
    const value = bag[key];
    if (typeof value === 'string' && ULID_RE.test(value)) return value;
  }
  for (const value of Object.values(bag)) {
    if (value !== null && typeof value === 'object') {
      const found = extractUlid(value, depth + 1);
      if (found !== null) return found;
    }
  }
  return null;
}

/**
 * Applies the mapping. `output` wins over `input` for the ulid (a create only
 * has it in the output; a delete only in the input).
 * Returns the ulid it resolved so the caller can drive editor side effects.
 */
export function applyToolInvalidations(
  queryClient: QueryClient,
  toolName: string,
  output: unknown,
  input?: unknown,
): { ulid: string | null; targets: InvalidationTarget[] } {
  const ulid = extractUlid(output) ?? extractUlid(input) ?? null;
  const targets = invalidationsFor(toolName, ulid);
  for (const target of targets) {
    void queryClient.invalidateQueries({ queryKey: target.queryKey, exact: target.exact });
  }
  return { ulid, targets };
}
