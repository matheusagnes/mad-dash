// Wire types for timelines & events — mirrors engine/timeline and
// App\Models\TimelineEvent `toApiArray()`.

import type { EventNumber, GoalState } from '@/shared/blocks/types';

/** Marker glyphs a timeline may choose (mirror of engine/timeline). */
export const TIMELINE_ICONS = [
  'flag',
  'rocket',
  'alert',
  'star',
  'bell',
  'cart',
  'wrench',
  'calendar',
] as const;

export type TimelineIcon = (typeof TIMELINE_ICONS)[number];

/** The palette the studio offers — CSS tokens, so dark mode follows. */
export const TIMELINE_COLORS = [
  'var(--c-1)',
  'var(--c-2)',
  'var(--c-3)',
  'var(--c-4)',
  'var(--c-5)',
  'var(--c-6)',
] as const;

/** Where a timeline's events may appear. */
export type TimelineScope = 'org' | 'dashboard' | 'dataset';

export interface TimelineRef {
  ulid: string;
  name: string;
}

export interface Timeline {
  ulid: string;
  name: string;
  description: string | null;
  icon: string;
  color: string;
  archived: boolean;
  scope: TimelineScope;
  dashboard: TimelineRef | null;
  dataset: TimelineRef | null;
  /** Null when the endpoint did not count them (single `show`). */
  eventsCount: number | null;
  createdAt: string | null;
  updatedAt: string | null;
}

/** The number of a card, or of a goal that ended, as it was when the event was marked. */
export interface MarkedNumber extends EventNumber {
  /** The filters that the card had, as "Name: value". */
  filters: string[];
  state: GoalState | null;
}

export interface TimelineEvent {
  ulid: string;
  timeline: TimelineRef | null;
  title: string;
  description: string | null;
  icon: string | null;
  color: string | null;
  allDay: boolean;
  /** 'YYYY-MM-DD' (all day) or 'YYYY-MM-DDTHH:mm', in the org timezone. */
  at: string;
  atUtc: string | null;
  /** Left out for who does not see what it came from. */
  number?: MarkedNumber;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface TimelinePayload {
  name: string;
  description?: string | null;
  icon?: string;
  color?: string;
  archived?: boolean;
  /** Scope, by public id. Both absent/null = organization-wide. */
  dashboard?: string | null;
  dataset?: string | null;
}

export interface EventPayload {
  title: string;
  at: string;
  description?: string | null;
  icon?: string | null;
  color?: string | null;
  /** The card whose number goes with a new event. Null takes the number out of one. */
  widget?: string | null;
  dashboard?: string;
  metric?: string;
  point?: string;
  params?: unknown;
  filters?: unknown;
  customerUlid?: string;
}

export interface TimelineListResult {
  items: Timeline[];
  meta: { page: number; perPage: number; total: number };
}

export interface EventListResult {
  items: TimelineEvent[];
  meta: { page: number; perPage: number; total: number };
}

/** What a CSV import did — a skipped row is a RESULT, not a failure. */
export interface ImportResult {
  imported: number;
  skipped: Array<{ line: number; reason: string }>;
}
