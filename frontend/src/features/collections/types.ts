import type { ResourcePermissions } from '@/features/access/permissions';
import type { GovernanceCard } from '@/features/governance/types';

/**
 * Frontend mirror of the collections contract:
 * - Collection     = a collection of the API
 * - CollectionRef  = its summary, embedded in every
 *                    dashboard / widget / dataset payload as `collection`
 *
 * `color` is a TOKEN NAME, never a hex value — the backend stores the token
 * and the studio maps it onto a theme color (see colors.ts), so a collection
 * stays readable in light and dark mode.
 */

export const COLLECTION_COLORS = [
  'blue',
  'teal',
  'amber',
  'violet',
  'pink',
  'green',
  'red',
  'slate',
] as const;

export type CollectionColor = (typeof COLLECTION_COLORS)[number];

export interface CollectionRef {
  permissions?: ResourcePermissions;
  ulid: string;
  name: string;
  color: CollectionColor | null;
}

export interface CollectionCounts {
  dashboards: number;
  widgets: number;
  datasets: number;
}

export interface Collection extends CollectionRef {
  slug: string;
  description: string | null;
  /**
   * Granular permissions: true = only granted members (and admins) see this
   * folder AND everything filed in it. A member without the grant never
   * receives the row at all.
   */
  restricted: boolean;
  /** The folder around it, when this member may see that one. */
  parentUlid: string | null;
  /** The organization goes by what is in it. Only administrators say so. */
  official: boolean;
  /** Whose personal folder it is. */
  person?: { ulid: string; name: string; you: boolean } | null;
  /** Whose it is, when it is of a customer. It is the one of the folder around it too. */
  customer?: { ulid: string; name: string } | null;
  counts: CollectionCounts;
  createdAt: string | null;
  updatedAt: string | null;
  /** Governance: this user's star and the org-wide pin (features/governance). */
  favorite?: boolean;
  pinned?: boolean;
}

/** POST/PATCH body (camelCase). */
export interface CollectionPayload {
  name: string;
  description?: string | null;
  color?: CollectionColor | null;
  parentUlid?: string | null;
  official?: boolean;
  /** Null is of no customer. */
  customerUlid?: string | null;
}

/** What goes together to a folder or to the trash. */
export interface FiledItem {
  type: 'dashboard' | 'widget' | 'dataset' | 'collection';
  ulid: string;
  name: string;
}

/** Who else sees something where it goes. */
export interface Opening {
  everybody?: boolean;
  /** Of the organization. */
  people: number;
  /** Of customers. Without a name, of the ones that this member does not know of. */
  customers?: { name?: string; people: number }[];
  /** What the people of customers would read every row of. */
  shared?: { dataSource: { name: string }; customer: { name: string } }[];
}

export interface Unused {
  counting: boolean;
  /** When it began. What was used only before is in the list too. */
  countedSince: string | null;
  days: number;
  items: GovernanceCard[];
  more: boolean;
}

/** Domains an item can be filed from — also the API path segment. */
export const COLLECTION_ITEM_KINDS = ['dashboards', 'widgets', 'datasets'] as const;
export type CollectionItemKind = (typeof COLLECTION_ITEM_KINDS)[number];

/**
 * The `?collection=` list-filter value, mirroring the backend contract:
 * '' (absent) = every item, 'none' = uncollected, anything else = a ulid.
 */
export type CollectionFilter = string;

export const COLLECTION_FILTER_ALL: CollectionFilter = '';
export const COLLECTION_FILTER_NONE: CollectionFilter = 'none';

export const TYPE_OF = {
  dashboards: 'dashboard',
  widgets: 'widget',
  datasets: 'dataset',
} as const satisfies Record<CollectionItemKind, FiledItem['type']>;
