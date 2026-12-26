import type { EChartableBlock } from './echarts/options';
import type { Look } from './types';

/** What the colors of a chart stand for, in the charts that are read by color. */
export interface Scale {
  cells: Array<{ value: number; shade?: Look | null }>;
  /** Some place has no number. */
  hasGaps: boolean;
}

export function scaleOf(block: EChartableBlock): Scale | null {
  if (block.type === 'calendar') return { cells: block.days, hasGaps: true };
  if (block.type !== 'heatmap') return null;
  const cells = block.values.flatMap((row, y) =>
    row.flatMap((value, x) => (value === null ? [] : [{ value, shade: block.shades[y]?.[x] }])),
  );
  return { cells, hasGaps: cells.length < block.values.length * block.xLabels.length };
}
