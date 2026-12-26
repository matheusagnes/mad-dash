/**
 * One icon and one CSS accent per node type, so the same object reads the
 * same way in the panel, the badge and the graph. Kept out of the components
 * to stop three files drifting into three different vocabularies.
 */
import {
  BarChart3,
  Bell,
  TableProperties,
  Boxes,
  Cable,
  Code2,
  Filter,
  LayoutDashboard,
  Link2,
  Mail,
  Share2,
  Sigma,
  Table2,
  Tag,
  type LucideIcon,
} from 'lucide-react';
import type { LineageLayer, LineageType } from '../types';

const ICONS: Record<LineageType, LucideIcon> = {
  datasource: Cable,
  table: Table2,
  dataset: Boxes,
  field: Tag,
  metric: Sigma,
  segment: Filter,
  widget: BarChart3,
  dashboard: LayoutDashboard,
  subscription: Mail,
  alert: Bell,
  outlet: TableProperties,
  publicLink: Link2,
  embedToken: Code2,
  share: Share2,
};

export function iconFor(type: string): LucideIcon {
  return ICONS[type as LineageType] ?? Boxes;
}

/** i18n key for a type label; `_other` gives the plural. */
export function typeLabelKey(type: string, count = 1): string {
  return `types.${type}`.concat(count === 1 ? '_one' : '_other');
}

/** Tailwind token classes per layer — one hue per band, used sparingly. */
export const LAYER_CLASSES: Record<LineageLayer, string> = {
  source: 'text-sky-600 dark:text-sky-400',
  model: 'text-violet-600 dark:text-violet-400',
  visual: 'text-emerald-600 dark:text-emerald-400',
  distribution: 'text-amber-600 dark:text-amber-400',
};
