/**
 * Icon per governable subject, in its own module so a light consumer (the
 * command palette, which lives in the studio's main chunk) can use it without
 * pulling the star, the badge and the collection colours in behind it.
 */
import { Boxes, ChartColumn, Folder, LayoutDashboard } from 'lucide-react';
import type { ComponentType } from 'react';
import type { GovernanceSubject } from './types';

export const SUBJECT_ICONS: Record<GovernanceSubject, ComponentType<{ className?: string }>> = {
  dashboard: LayoutDashboard,
  widget: ChartColumn,
  dataset: Boxes,
  collection: Folder,
};
