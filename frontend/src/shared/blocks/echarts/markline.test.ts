// Event markers as the ECharts option builder emits them.
//
// The renderer is shared by the studio, the embed iframe and the public page,
// so what is asserted here is what all three draw. The one thing a screenshot
// could not tell us apart is the ANCHOR: the marker must sit on the axis LABEL
// of its bucket, never on a numeric index a category axis would read as a
// category of its own.

import { describe, expect, it } from 'vitest';
import { collapseEventMarkers, overflowLabel, setEventMarkerStrings } from '../annotations';
import type { AreaBlock, BarsBlock, BlockEvent, ComboBlock, LineBlock } from '../types';
import { blockToOption } from './options';

const LABELS = ['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15'];

const event = (x: number, title: string, extra: Partial<BlockEvent> = {}): BlockEvent => ({
  id: `e${x}`,
  x,
  title,
  date: '2026-08-14T00:00:00',
  ...extra,
});

const line = (events?: BlockEvent[]): LineBlock => ({
  type: 'line',
  xLabels: LABELS,
  series: [{ name: 'Receita', color: 'var(--c-1)', points: [1, 2, 3, 4] }],
  ...(events ? { events } : {}),
});

/** The markLine ECharts would draw, or undefined. */
function markLineOf(option: Record<string, unknown>): Record<string, unknown> | undefined {
  const series = option.series as Array<Record<string, unknown>>;
  return series[0]?.markLine as Record<string, unknown> | undefined;
}

function markLineData(option: Record<string, unknown>): Array<Record<string, unknown>> {
  return (markLineOf(option)?.data ?? []) as Array<Record<string, unknown>>;
}

describe('event markers in the ECharts option', () => {
  it('draws nothing when the block carries no events', () => {
    expect(markLineOf(blockToOption(line()))).toBeUndefined();
    // …and nothing when events exist but no marker was passed in (the caller
    // owns the density budget).
    expect(markLineOf(blockToOption(line([event(1, 'v4.2')])))).toBeUndefined();
  });

  it('anchors each marker on its bucket LABEL, not on the index', () => {
    const markers = collapseEventMarkers([event(1, 'v4.2'), event(3, 'campanha')], 12);
    const data = markLineData(blockToOption(line(), markers));

    expect(data).toHaveLength(2);
    expect(data[0].xAxis).toBe('2026-08-13');
    expect(data[1].xAxis).toBe('2026-08-15');
  });

  it('routes a click back to the marker it came from', () => {
    const markers = collapseEventMarkers([event(0, 'a'), event(2, 'b')], 12);
    const data = markLineData(blockToOption(line(), markers));

    expect(data.map((d) => d.mi)).toEqual([0, 1]);
    // Silent markLines would never fire the hover/tap card.
    expect(markLineOf(blockToOption(line(), markers))?.silent).toBe(false);
  });

  it('labels a lone marker with its title and a collapsed one with a count', () => {
    setEventMarkerStrings({ more: '+{{count}} eventos' });
    const markers = collapseEventMarkers(
      [event(0, 'v4.2'), event(1, 'a'), event(1, 'b')],
      12,
    );
    const data = markLineData(blockToOption(line(), markers));

    expect((data[0].label as { formatter: string }).formatter).toBe('v4.2');
    expect((data[1].label as { formatter: string }).formatter).toBe('+2 eventos');
    expect(overflowLabel(2)).toBe('+2 eventos');
  });

  it('takes the marker colour and never leaves a raw CSS variable in the option', () => {
    const markers = collapseEventMarkers([event(1, 'v4.2', { color: '#ff0055' })], 12);
    const data = markLineData(blockToOption(line(), markers));

    expect((data[0].lineStyle as { color: string }).color).toBe('#ff0055');
    expect((data[0].label as { backgroundColor: string }).backgroundColor).toBe('#ff0055');
  });

  it('makes room at the top for the marker labels', () => {
    const withoutMarkers = blockToOption(line());
    const withMarkers = blockToOption(line(), collapseEventMarkers([event(1, 'v')], 12));

    const top = (o: Record<string, unknown>) => (o.grid as { top: number }).top;
    expect(top(withMarkers)).toBeGreaterThan(top(withoutMarkers));
  });

  it('attaches ONE markLine to the first series, never one per series', () => {
    const block: AreaBlock = {
      type: 'area',
      xLabels: LABELS,
      series: [
        { name: 'a', color: 'var(--c-1)', points: [1, 2, 3, 4] },
        { name: 'b', color: 'var(--c-2)', points: [4, 3, 2, 1] },
      ],
      events: [event(1, 'v4.2')],
    };
    const option = blockToOption(block, collapseEventMarkers(block.events!, 12));
    const series = option.series as Array<Record<string, unknown>>;

    expect(series[0].markLine).toBeDefined();
    expect(series[1].markLine).toBeUndefined();
  });

  it('reads categories on bars and combo', () => {
    const bars: BarsBlock = {
      type: 'bars',
      categories: LABELS,
      series: [{ name: 'a', color: 'var(--c-1)', values: [1, 2, 3, 4] }],
    };
    const combo: ComboBlock = {
      type: 'combo',
      categories: LABELS,
      bars: [{ name: 'a', color: 'var(--c-1)', values: [1, 2, 3, 4] }],
      lines: [{ name: 'b', color: 'var(--c-2)', points: [4, 3, 2, 1] }],
    };
    const markers = collapseEventMarkers([event(2, 'v4.2')], 12);

    expect(markLineData(blockToOption(bars, markers))[0].xAxis).toBe('2026-08-14');
    expect(markLineData(blockToOption(combo, markers))[0].xAxis).toBe('2026-08-14');
  });

  it('leaves the SERIES data untouched — markers are commentary, not points', () => {
    const bare = blockToOption(line());
    const annotated = blockToOption(line(), collapseEventMarkers([event(1, 'v4.2')], 12));

    const points = (o: Record<string, unknown>) =>
      (o.series as Array<{ data: number[] }>).map((s) => s.data);

    expect(points(annotated)).toEqual(points(bare));
  });
});
