// The block payload's event key, through the runtime validator.
//
// The validator is the last line between a server bug and a chart drawing a
// confident lie, so the rule pinned here is the harsh one: an event whose
// POSITION is unusable is dropped, never defaulted. A marker at bucket 0 that
// belonged at bucket 9 is worse than no marker at all.

import { describe, expect, it } from 'vitest';
import { validateBlock } from './validate';
import type { LineBlock, TrendBlock } from '../types';

const rawLine = (extra: Record<string, unknown>) => ({
  type: 'line',
  xLabels: ['2026-08-13', '2026-08-14'],
  series: [{ name: 'Receita', color: 'var(--c-1)', points: [1, 2] }],
  ...extra,
});

const EVENT = {
  id: '01hq',
  x: 1,
  title: 'v4.2 no ar',
  description: 'Checkout novo',
  date: '2026-08-14T00:00:00',
  allDay: false,
  color: 'var(--c-2)',
  icon: 'rocket',
  timeline: 'Releases',
};

describe('block events', () => {
  it('passes a well-formed event through with every field', () => {
    const block = validateBlock(rawLine({ events: [EVENT] })) as LineBlock;

    expect(block.events).toEqual([EVENT]);
  });

  it('is absent when the server sent nothing', () => {
    const block = validateBlock(rawLine({})) as LineBlock;
    expect(block.events).toBeUndefined();
    expect(block.eventsDropped).toBeUndefined();
  });

  it('drops an event with no id, title, date or usable position', () => {
    const block = validateBlock(
      rawLine({
        events: [
          { ...EVENT, id: undefined },
          { ...EVENT, title: undefined },
          { ...EVENT, date: undefined },
          { ...EVENT, x: -1 },
          { ...EVENT, x: 1.5 },
          { ...EVENT, x: 'first' },
          'not an object',
          EVENT,
        ],
      }),
    ) as LineBlock;

    expect(block.events).toHaveLength(1);
    expect(block.events?.[0].id).toBe('01hq');
  });

  it('refuses a colour that is not a CSS colour — it lands in a style attribute', () => {
    const block = validateBlock(
      rawLine({ events: [{ ...EVENT, color: 'url(javascript:alert(1))' }] }),
    ) as LineBlock;

    expect(block.events?.[0].color).toBeUndefined();
  });

  it('keeps the number of an event, and drops one that is not a number', () => {
    const number = { label: 'Receita', value: 496, target: 310 };
    const read = (sent: unknown) =>
      (validateBlock(rawLine({ events: [{ ...EVENT, number: sent }] })) as LineBlock).events?.[0]
        .number;
    expect(read(number)).toEqual(number);
    expect(read({ label: 'Receita', value: '<img src=x>' })).toBeUndefined();
    expect(read('496')).toBeUndefined();
  });

  it('normalizes allDay: only an explicit false survives', () => {
    const events = [
      { ...EVENT, id: 'a', allDay: false },
      { ...EVENT, id: 'b', allDay: true },
      { ...EVENT, id: 'c', allDay: undefined },
    ];
    const block = validateBlock(rawLine({ events })) as LineBlock;

    expect(block.events?.map((e) => e.allDay)).toEqual([false, undefined, undefined]);
  });

  it('carries the dropped count only alongside events, and only when positive', () => {
    const withDrop = validateBlock(rawLine({ events: [EVENT], eventsDropped: 8 })) as LineBlock;
    expect(withDrop.eventsDropped).toBe(8);

    const zero = validateBlock(rawLine({ events: [EVENT], eventsDropped: 0 })) as LineBlock;
    expect(zero.eventsDropped).toBeUndefined();

    // A count with nothing to count is meaningless.
    const orphan = validateBlock(rawLine({ eventsDropped: 8 })) as LineBlock;
    expect(orphan.eventsDropped).toBeUndefined();
  });

  it('rides on every annotatable block type, not just line', () => {
    const trend = validateBlock({
      type: 'trend',
      value: 3,
      points: [1, 2, 3],
      events: [EVENT],
    }) as TrendBlock;

    expect(trend.events).toHaveLength(1);
  });

  it('leaves the SERIES payload byte-identical — events are commentary', () => {
    const bare = validateBlock(rawLine({}));
    const annotated = validateBlock(rawLine({ events: [EVENT], eventsDropped: 3 })) as LineBlock;

    const rest: Record<string, unknown> = { ...annotated };
    delete rest.events;
    delete rest.eventsDropped;
    expect(rest).toEqual(bare);
  });
});
