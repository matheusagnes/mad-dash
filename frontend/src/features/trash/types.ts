/**
 * Frontend mirror of the trash contract:
 *
 *   GET    /api/v1/trash                         list, paginated
 *   POST   /api/v1/trash/{type}/{ulid}/restore   restore
 *   DELETE /api/v1/trash/{type}/{ulid}           permanent, admin only
 *
 * The API deliberately emits MACHINE KEYS for everything explanatory
 * (`impact[].key`, `notes[].key`) and never UI copy — the studio renders them
 * through `trash:impact.*` so the reader gets their own language.
 */

/** The soft-deleting types, in the order the API lists them. */
export const TRASH_TYPES = [
  'dashboard',
  'widget',
  'dataset',
  'datasource',
  'collection',
  'snippet',
  'term',
  'goal',
  'letterhead',
  'region',
  'alert',
  'subscription',
  'channel',
  'timeline',
  'event',
] as const;

export type TrashType = (typeof TRASH_TYPES)[number];

/**
 * One consequence of the deletion (or of the restore). `key` indexes
 * `trash:impact.*`; `count` is the interpolation when the copy is plural.
 */
export interface TrashNote {
  key: string;
  count?: number;
}

export interface TrashItem {
  type: TrashType;
  ulid: string;
  /** Alerts and subscriptions borrow their parent's name; may be null. */
  name: string | null;
  deletedAt: string | null;
  /** deletedAt + the retention window; null while something still uses the item. */
  expiresAt: string | null;
  /** Null when the deletion happened without a session (console, seeders). */
  deletedBy: { ulid: string; name: string } | null;
  impact: TrashNote[];
}

export interface TrashListResult {
  items: TrashItem[];
  meta: {
    page: number;
    perPage: number;
    total: number;
    /** Server-configured window; the copy never hardcodes a number. */
    retentionDays: number;
    types: TrashType[];
  };
}

export interface TrashRestoreResult {
  type: TrashType;
  ulid: string;
  name: string | null;
  notes: TrashNote[];
}

export interface TrashFilters {
  type?: TrashType | null;
  search?: string;
  page?: number;
}

/**
 * The minimum organization role each type needs to be RESTORED — a mirror of
 * App\Services\Trash\TrashRegistry, because restoring is the inverse of
 * deleting and must never be easier. The server enforces it; this map only
 * spares a member a guaranteed 403 and a dead button.
 */
const RESTORE_ROLE: Record<TrashType, 'admin' | 'editor'> = {
  dashboard: 'admin',
  widget: 'editor',
  dataset: 'admin',
  datasource: 'admin',
  collection: 'admin',
  snippet: 'editor',
  term: 'editor',
  goal: 'editor',
  letterhead: 'editor',
  region: 'editor',
  alert: 'editor',
  subscription: 'editor',
  channel: 'admin',
  timeline: 'editor',
  event: 'editor',
};

const RANK: Record<string, number> = { viewer: 0, editor: 1, admin: 2, owner: 3 };

export function canRestoreType(type: TrashType, role: string | null): boolean {
  return role !== null && (RANK[role] ?? -1) >= RANK[RESTORE_ROLE[type]];
}

/**
 * Where a restored object lives, so the "restaurado" toast can link straight
 * to it. Four types have no screen of their own — a folder, a snippet, an
 * alert and a subscription are all edited from inside something else — and
 * they return null rather than a link that 404s. A channel has no screen
 * either, but it does have a section: the settings page it is listed on.
 */
export function trashItemHref(type: TrashType, ulid: string): string | null {
  switch (type) {
    case 'dashboard':
      return `/dashboards/${ulid}`;
    case 'widget':
      return `/widgets/${ulid}/edit`;
    case 'dataset':
      return `/models/${ulid}`;
    case 'datasource':
      return `/connections/${ulid}`;
    case 'term':
      return '/glossary';
    case 'goal':
      return `/goals/${ulid}`;
    case 'channel':
      return '/settings';
    case 'timeline':
    case 'event':
      return '/timelines';
    default:
      return null;
  }
}
