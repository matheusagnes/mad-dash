// The density guard: how a payload of events becomes the markers a chart draws.
//
// This is the rule that keeps a phone-width card readable, so its edges are
// pinned here: grouping by bucket, the width→budget curve, the collapsed
// overflow marker and the label each one gets.

import { describe, expect, it } from 'vitest';
import {
  collapseEventMarkers,
  formatEventDate,
  MAX_EVENT_MARKERS,
  markerBudget,
  markerLabel,
  overflowLabel,
  setEventMarkerStrings,
} from './annotations';
import type { BlockEvent } from './types';

const event = (x: number, title: string, extra: Partial<BlockEvent> = {}): BlockEvent => ({
  id: `e${x}-${title}`,
  x,
  title,
  date: '2026-08-14T00:00:00',
  ...extra,
});

describe('markerBudget', () => {
  it('falls back to the ceiling when the width is unknown', () => {
    expect(markerBudget(undefined)).toBe(MAX_EVENT_MARKERS);
    expect(markerBudget(0)).toBe(MAX_EVENT_MARKERS);
    expect(markerBudget(Number.NaN)).toBe(MAX_EVENT_MARKERS);
  });

  it('never drops below two markers, even on a phone-width card', () => {
    // A 190px paired KPI card: one marker would mean a "+2" badge and nothing
    // else, which reads worse than two rules.
    expect(markerBudget(190)).toBe(2);
    expect(markerBudget(60)).toBe(2);
  });

  it('scales with width and stops at the ceiling', () => {
    expect(markerBudget(450)).toBe(5);
    expect(markerBudget(900)).toBe(10);
    expect(markerBudget(4000)).toBe(MAX_EVENT_MARKERS);
  });
});

describe('collapseEventMarkers', () => {
  it('returns nothing for no events', () => {
    expect(collapseEventMarkers([], 5)).toEqual([]);
  });

  it('groups events that share a bucket into ONE marker', () => {
    const markers = collapseEventMarkers(
      [event(2, 'v4.1'), event(2, 'v4.2'), event(5, 'campanha')],
      12,
    );

    expect(markers).toHaveLength(2);
    expect(markers[0].x).toBe(2);
    expect(markers[0].events.map((e) => e.title)).toEqual(['v4.1', 'v4.2']);
    expect(markers[1].x).toBe(5);
    expect(markers.every((m) => !m.overflow)).toBe(true);
  });

  it('orders markers by axis position whatever the payload order', () => {
    const markers = collapseEventMarkers([event(9, 'tarde'), event(1, 'cedo')], 12);
    expect(markers.map((m) => m.x)).toEqual([1, 9]);
  });

  it('collapses the tail into a single overflow marker', () => {
    const events = Array.from({ length: 10 }, (_, i) => event(i, `e${i}`));
    const markers = collapseEventMarkers(events, 3);

    expect(markers).toHaveLength(3);
    expect(markers.slice(0, 2).every((m) => !m.overflow)).toBe(true);

    const overflow = markers[2];
    expect(overflow.overflow).toBe(true);
    // Everything from the third bucket on, positioned at the first it swallowed.
    expect(overflow.x).toBe(2);
    expect(overflow.events).toHaveLength(8);
  });

  it('keeps the HEAD so a resize never reshuffles which events are visible', () => {
    const events = Array.from({ length: 6 }, (_, i) => event(i, `e${i}`));
    const wide = collapseEventMarkers(events, 6);
    const narrow = collapseEventMarkers(events, 3);

    expect(wide.map((m) => m.x)).toEqual([0, 1, 2, 3, 4, 5]);
    expect(narrow.slice(0, 2).map((m) => m.x)).toEqual(wide.slice(0, 2).map((m) => m.x));
  });

  it('carries the first event colour and only keeps an icon for a lone event', () => {
    const [single, grouped] = collapseEventMarkers(
      [
        event(0, 'só', { color: 'var(--c-2)', icon: 'rocket' }),
        event(1, 'a', { color: 'var(--c-3)', icon: 'flag' }),
        event(1, 'b', { color: 'var(--c-4)', icon: 'bell' }),
      ],
      12,
    );

    expect(single.color).toBe('var(--c-2)');
    expect(single.icon).toBe('rocket');
    expect(grouped.color).toBe('var(--c-3)');
    expect(grouped.icon).toBeUndefined();
  });
});

describe('markerLabel', () => {
  it('shows the title of a lone event, truncated when long', () => {
    const [marker] = collapseEventMarkers([event(0, 'v4.2')], 12);
    expect(markerLabel(marker, overflowLabel)).toBe('v4.2');

    const [long] = collapseEventMarkers([event(0, 'uma migração muito comprida de verdade')], 12);
    expect(markerLabel(long, overflowLabel)).toHaveLength(22);
    expect(markerLabel(long, overflowLabel).endsWith('…')).toBe(true);
  });

  it('shows a count for a grouped or collapsed marker, in the pushed locale', () => {
    setEventMarkerStrings({ more: '+{{count}} events' });
    const [marker] = collapseEventMarkers([event(0, 'a'), event(0, 'b')], 12);
    expect(markerLabel(marker, overflowLabel)).toBe('+2 events');

    // The side channel is how the embed and the public page localize the one
    // string a chart draws by itself.
    setEventMarkerStrings({ more: '+{{count}} eventos' });
    expect(markerLabel(marker, overflowLabel)).toBe('+2 eventos');
  });

  it('ignores an empty push rather than blanking the label', () => {
    setEventMarkerStrings({ more: '   ' });
    const [marker] = collapseEventMarkers([event(0, 'a'), event(0, 'b')], 12);
    expect(markerLabel(marker, overflowLabel)).toBe('+2 eventos');
  });
});

describe('formatEventDate', () => {
  it('drops the time for an all-day event', () => {
    const text = formatEventDate(event(0, 'x', { date: '2026-08-14T00:00:00' }), 'pt-BR');
    expect(text).toContain('14');
    expect(text).not.toContain(':');
  });

  it('keeps the time when the author gave one', () => {
    const text = formatEventDate(
      event(0, 'x', { date: '2026-08-14T09:30:00', allDay: false }),
      'pt-BR',
    );
    expect(text).toContain('09:30');
  });

  it('never crashes on an unparseable date', () => {
    expect(formatEventDate(event(0, 'x', { date: 'ontem' }), 'pt-BR')).toBe('ontem');
  });
});
