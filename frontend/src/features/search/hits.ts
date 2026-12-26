import { Boxes, Cable, ChartColumn, Folder, LayoutDashboard, type LucideIcon } from 'lucide-react';
import type { TFunction } from 'i18next';
import type { SearchGroup, SearchHit } from './types';

export const GROUP_ICONS: Record<SearchGroup, LucideIcon> = {
  dashboards: LayoutDashboard,
  widgets: ChartColumn,
  datasets: Boxes,
  datasources: Cable,
  collections: Folder,
};

/**
 * Where Enter takes each kind of hit: the surface a user actually wants after
 * searching for it. Collections have no page of their own, so they open the
 * dashboards list already narrowed to that folder.
 */
export function hrefFor(group: SearchGroup, hit: SearchHit, canEdit: boolean): string {
  switch (group) {
    case 'dashboards':
      return `/dashboards/${hit.ulid}`;
    case 'widgets':
      return `/widgets/${hit.ulid}${canEdit ? '/edit' : ''}`;
    case 'datasets':
      return `/models/${hit.ulid}`;
    case 'datasources':
      return `/connections/${hit.ulid}`;
    case 'collections':
      return `/dashboards?collection=${hit.ulid}`;
  }
}

/** Secondary line: the description, or the group's own metadata when absent. */
export function subtitleFor(group: SearchGroup, hit: SearchHit, t: TFunction): string {
  if (hit.description) return hit.description;

  const extra = hit.extra ?? {};
  const pick = (key: string) => (typeof extra[key] === 'string' ? (extra[key] as string) : '');

  switch (group) {
    case 'widgets':
      return pick('kind') === 'sql' ? 'SQL' : pick('dataset');
    case 'datasets':
      return pick('dataSource');
    case 'datasources':
      return t(`connections:engines.${pick('engine')}`, { defaultValue: '' });
    default:
      return '';
  }
}
