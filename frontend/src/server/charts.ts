/**
 * The charts of the studio for the server, which draws them in files and messages. It runs in
 * a JavaScript engine without a browser (backend/engine/chart), from the same `blockToOption`,
 * so that both draw the same.
 */
import { collapseEventMarkers, markerBudget } from '@/shared/blocks/annotations';
import { echarts } from '@/shared/blocks/echarts/core';
import { blockToOption, heightFor, isEChartable } from '@/shared/blocks/echarts/options';
import { setThemeVariables } from '@/shared/blocks/echarts/theme';
import { setBlockLocale } from '@/shared/blocks/format';
import type { Block } from '@/shared/blocks/types';
import { createIntl } from './intl';
import type { LocaleData } from './intl-data';

/** Written by the build: see vite.charts.config.ts. */
declare const __INTL__: Record<string, LocaleData>;

interface Asked {
  block: Block;
  width: number;
  /** 0 is the one that the studio gives to the chart. */
  height: number;
  locale: string;
  /** The variables of the theme, as `--c-1`. */
  theme: Record<string, string>;
  maxPoints: number;
}

type Drawn = { svg: string; height: number } | { refused: 'not_a_chart' | 'too_many_points' };

interface Host {
  Intl: unknown;
  /** Given by the server. */
  textWidth: (text: string, font: string) => number;
  drawChart: (asked: string) => string;
}
const host = globalThis as unknown as Host;
host.Intl = createIntl(__INTL__);

echarts.setPlatformAPI({
  measureText: ((text: string, font?: string) => ({
    width: host.textWidth(text, font ?? ''),
  })) as never,
});

function draw({ block, width, height, locale, theme, maxPoints }: Asked): Drawn {
  if (!isEChartable(block)) return { refused: 'not_a_chart' };
  setBlockLocale(locale);
  setThemeVariables(theme);
  const markers = collapseEventMarkers(block.events ?? [], markerBudget(width));
  const option = blockToOption(block, markers);
  const series = (option.series ?? []) as Array<{ data?: unknown[] }>;
  if (series.reduce((sum, { data }) => sum + (data?.length ?? 0), 0) > maxPoints) {
    return { refused: 'too_many_points' };
  }
  const size = { width, height: height || heightFor(block) };
  const chart = echarts.init(null, undefined, { renderer: 'svg', ssr: true, ...size });
  try {
    chart.setOption({ ...option, animation: false });
    return { svg: chart.renderToSVGString(), height: size.height };
  } finally {
    chart.dispose();
  }
}

host.drawChart = (asked) => JSON.stringify(draw(JSON.parse(asked) as Asked));
