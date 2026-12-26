// Event markers: the density guard and the marker model every skin draws.
//
// The server decides WHICH events belong on a chart and at which bucket
// (App\Services\Timelines\TimelineAnnotator). This module decides how many of
// them may be DRAWN — a question only the client can answer, because it
// depends on how wide the card actually is. A 190px KPI card on a phone and a
// full-width chart on a 27" display receive the same payload.
//
// Pure and dependency-free on purpose: `src/shared` feeds every Vite entry, so
// this is importable from the embed and the public page (Tailwind-free,
// studio-free — see scripts/check-shared-css.mjs).

import type { BlockEvent } from './types';

/**
 * Ceiling on markers drawn at once, whatever the width. Twelve vertical rules
 * across a chart is already the point where the DATA stops being the thing you
 * see; past it the overflow collapses into a single "+N" marker.
 */
export const MAX_EVENT_MARKERS = 12;

/**
 * Horizontal budget per marker, in CSS px. A marker is a 1px rule plus a short
 * label; below ~90px apart the labels overlap into soup, so this is what makes
 * the guard responsive instead of a fixed number that is wrong at both ends.
 */
const PX_PER_MARKER = 90;

/**
 * How many markers a chart of this width may draw.
 *
 * Two is the floor: with one marker allowed, EVERY chart with two events would
 * show a "+2" badge and nothing else, which is worse than a crowded axis. An
 * unknown width (server render, jsdom) falls back to the ceiling.
 */
export function markerBudget(widthPx: number | undefined): number {
  if (widthPx === undefined || !Number.isFinite(widthPx) || widthPx <= 0) {
    return MAX_EVENT_MARKERS;
  }
  return Math.max(2, Math.min(MAX_EVENT_MARKERS, Math.floor(widthPx / PX_PER_MARKER)));
}

/** One drawn marker: a position plus the events that live at it. */
export interface EventMarker {
  /** Axis index the vertical rule sits on. */
  x: number;
  /** Every event this marker stands for, in payload order. */
  events: BlockEvent[];
  /** true → this is the collapsed overflow marker ("+8"). */
  overflow: boolean;
  /** Line/label color: the first event's, or the neutral token when mixed. */
  color?: string;
  /** Glyph of the first event (only meaningful for a single-event marker). */
  icon?: string;
}

/**
 * Collapses a payload's events into at most `budget` drawn markers.
 *
 * Two passes, in this order and for different reasons:
 *
 *  1. GROUP BY BUCKET. Three deploys on the same day are one day on the axis —
 *     drawing three rules on top of each other is not extra information, it is
 *     a thicker line. They become one marker whose card lists all three.
 *  2. COLLAPSE THE TAIL. If distinct buckets still exceed the budget, the
 *     first `budget - 1` are kept as they are and everything after them merges
 *     into ONE overflow marker, positioned at the first bucket it swallowed
 *     and labelled with its total count. Keeping the head (rather than, say,
 *     the "most important" markers) is what makes the result stable: the same
 *     chart resized twice never reshuffles which events are individually
 *     visible.
 */
export function collapseEventMarkers(events: BlockEvent[], budget: number): EventMarker[] {
  if (events.length === 0) return [];

  const limit = Math.max(1, Math.floor(budget));

  // 1. group by axis position, preserving first-seen order.
  const byX = new Map<number, BlockEvent[]>();
  for (const event of events) {
    const at = byX.get(event.x);
    if (at) at.push(event);
    else byX.set(event.x, [event]);
  }

  const grouped: EventMarker[] = [...byX.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([x, list]) => ({
      x,
      events: list,
      overflow: false,
      color: list[0].color,
      icon: list.length === 1 ? list[0].icon : undefined,
    }));

  if (grouped.length <= limit) return grouped;

  // 2. collapse the tail into one marker.
  const kept = grouped.slice(0, Math.max(0, limit - 1));
  const rest = grouped.slice(Math.max(0, limit - 1));

  return [
    ...kept,
    {
      x: rest[0].x,
      events: rest.flatMap((marker) => marker.events),
      overflow: true,
      color: undefined,
      icon: undefined,
    },
  ];
}

/**
 * The "+N eventos" copy. `shared/blocks` may not import the app's i18n (the
 * embed and the public page each run their own detached i18next), so the
 * template arrives through the same module-level side channel `format.ts`
 * uses for the locale. Its `{{count}}` placeholder is filled per marker.
 *
 * Non-plural on purpose: an overflow marker always stands for two events or
 * more, so the singular form can never be reached.
 */
let overflowTemplate = '+{{count}} eventos';

/** Set the overflow-marker copy (studio + embed + public entries). */
export function setEventMarkerStrings(strings: { more?: string }): void {
  if (strings.more && strings.more.trim() !== '') overflowTemplate = strings.more;
}

export function overflowLabel(count: number): string {
  return overflowTemplate.replace('{{count}}', String(count));
}

/**
 * The text drawn NEXT to the rule. Deliberately terse: an axis is not a place
 * to read a sentence, the full title and description live in the card.
 */
export function markerLabel(marker: EventMarker, plusLabel: (count: number) => string): string {
  if (marker.overflow || marker.events.length > 1) {
    return plusLabel(marker.events.length);
  }
  const title = marker.events[0].title;
  return title.length > 22 ? `${title.slice(0, 21)}…` : title;
}

/**
 * The event's date as the viewer reads it. `allDay` events show no time —
 * "14 de agosto" is what the author wrote and "14 de agosto 00:00" would be an
 * invented precision.
 */
export function formatEventDate(
  event: Pick<BlockEvent, 'date' | 'allDay'>,
  locale: string,
): string {
  const parsed = new Date(event.date);
  if (Number.isNaN(parsed.getTime())) return event.date;

  return event.allDay === false
    ? parsed.toLocaleString(locale, {
        day: '2-digit',
        month: 'short',
        year: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      })
    : parsed.toLocaleDateString(locale, { day: '2-digit', month: 'short', year: 'numeric' });
}
