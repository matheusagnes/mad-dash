// The charts whose shape is not a line of labels against numbers.

import { firstWeekday } from '@/shared/formats';
import type {
  BoxplotBlock,
  CalendarBlock,
  HeatmapBlock,
  RadarBlock,
  SankeyBlock,
  TreeBlock,
  TreeNode,
  WaterfallBlock,
} from '../types';
import { categoryColor, categoryColors } from '../category-color';
import { formatDate, formatLabel, formatNumber, getBlockLocale } from '../format';
import { gaps } from '../gaps';
import { blockTexts } from '../texts';
import { inkOn, mix } from '../color';
import { catAxis, frame, money, shadeColor, valAxis, valueLabel } from './parts';
import { fmtBR, resolveColor, type ResolvedTheme } from './theme';
import { lines, tip, tooltipOf } from './tip';

export type ShapeBlock =
  | HeatmapBlock
  | CalendarBlock
  | WaterfallBlock
  | RadarBlock
  | TreeBlock
  | SankeyBlock
  | BoxplotBlock;

type Option = Record<string, unknown>;

/** ECharts asks for one with every heat map. The server already chose the colors. */
const NO_VISUAL = { show: false, min: 0, max: 1, inRange: { opacity: [1, 1] } };

export function shapeToOption(block: ShapeBlock, t: ResolvedTheme, base: Option): Option {
  const col = (c: string | undefined, name: string) =>
    resolveColor(c ?? categoryColor(name), t.palette[0]!);

  switch (block.type) {
    case 'heatmap': {
      const xs = block.xLabels.map((l) => formatLabel(l, block.labelFormat));
      const ys = block.yLabels.map((l) => formatLabel(l, block.yFormat));
      const say = money(block.unit, block.format);
      const isRead = block.showValues === true || xs.length * ys.length <= 96;
      const data = block.values.flatMap((row, y) =>
        row.map((value, x) => {
          const color = shadeColor(t, block.shades[y]?.[x]);
          const keys: Array<[string | undefined, string | null]> = [
            [block.xKey, block.xLabels[x]!],
            [block.yKey, block.yLabels[y]!],
            // Without a text there is no value.
            [block.xPoint, block.xLabels[x] || null],
            [block.yPoint, block.yLabels[y] || null],
          ];
          return {
            value: [x, y, value ?? '-'],
            itemStyle: { color },
            label: { show: isRead && value !== null, color: inkOn(color) },
            k: Object.fromEntries(keys.filter(([key]) => key !== undefined)),
          };
        }),
      );
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ({ value: [x, y, v] }: { value: [number, number, number] }) =>
            tip`${ys[y]!} × ${xs[x]!}<br/><b>${say(v)}</b>`,
        ),
        grid: { ...frame(t, { legend: 'off' }).grid, top: 8, right: 8 },
        xAxis: catAxis(t, xs),
        yAxis: { ...catAxis(t, ys), inverse: true },
        visualMap: NO_VISUAL,
        series: [
          {
            type: 'heatmap',
            data,
            label: {
              fontSize: 10,
              formatter: ({ value }: { value: [number, number, number] }) =>
                fmtBR(value[2], block.format),
            },
            labelLayout: { hideOverlap: true },
            itemStyle: { borderColor: t.surface, borderWidth: 2, borderRadius: 3 },
          },
        ],
      };
    }

    case 'calendar': {
      const years = [...new Set(block.days.map((d) => d.date.slice(0, 4)))].sort();
      const locale = getBlockLocale();
      const names = (
        count: number,
        options: Intl.DateTimeFormatOptions,
        at: (i: number) => Date,
      ) => {
        const format = new Intl.DateTimeFormat(locale, { ...options, timeZone: 'UTC' });
        return Array.from({ length: count }, (_, i) => format.format(at(i)).replace('.', ''));
      };
      const months = names(12, { month: 'short' }, (i) => new Date(Date.UTC(2026, i, 1)));
      // The 4th of January of 2026 is a Sunday.
      const weekdays = names(7, { weekday: 'narrow' }, (i) => new Date(Date.UTC(2026, 0, 4 + i)));
      const say = money(block.unit, block.format);
      const rows = years.map((year) => block.days.filter((d) => d.date.startsWith(year)));
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ({ value: [date, v] }: { value: [string, number] }) =>
            tip`${formatDate(date, 'long') ?? date}<br/><b>${say(v)}</b>`,
        ),
        visualMap: { ...NO_VISUAL, seriesIndex: years.map((_, i) => i) },
        calendar: rows.map((days, i) => {
          const dates = days.map((d) => d.date).sort();
          return {
            top: 26 + i * 140,
            left: 34,
            right: 10,
            cellSize: ['auto', 14],
            range: years.length > 1 ? years[i] : [dates[0], dates[dates.length - 1]],
            splitLine: { lineStyle: { color: t.muted, width: 1 } },
            itemStyle: { color: 'transparent', borderColor: t.grid, borderWidth: 1 },
            yearLabel: { show: years.length > 1, color: t.muted, fontSize: 12, margin: 22 },
            monthLabel: { nameMap: months, color: t.muted, fontSize: 11 },
            dayLabel: {
              nameMap: weekdays,
              color: t.muted,
              fontSize: 10,
              firstDay: firstWeekday() % 7,
            },
          };
        }),
        series: rows.map((days, i) => ({
          type: 'heatmap',
          coordinateSystem: 'calendar',
          calendarIndex: i,
          data: days.map((d) => ({
            value: [d.date, d.value],
            itemStyle: { color: shadeColor(t, d.shade) },
            k: d.k,
          })),
        })),
      };
    }

    case 'waterfall': {
      const total = block.totalLabel || blockTexts().total;
      const labels = [...block.steps.map((s) => formatLabel(s.label, block.labelFormat)), total];
      const bars = [
        ...block.steps.map((s) => ({ ...s, color: t.tones[s.tone] })),
        { value: block.total, from: 0, to: block.total, color: t.palette[0]! },
      ];
      const signed = block.format
        ? { ...block.format, signed: true }
        : ({ kind: 'number', signed: true } as const);
      const say = (i: number) =>
        fmtBR(bars[i]!.value, i < block.steps.length ? signed : block.format);
      const part = (value: number, color: string) => ({ value, itemStyle: { color } });
      const { grid } = frame(t, { legend: 'off', axes: block.axes }, { top: 18 });
      const stack = { type: 'bar', stack: 'steps', barMaxWidth: 46 };
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ([{ dataIndex: i }]: [{ dataIndex: number }]) => {
            const value = tip`${labels[i]!}<br/><b>${say(i)}</b>${block.unit ? ` ${block.unit}` : ''}`;
            return i < block.steps.length
              ? lines(value, tip`${blockTexts().total}: ${fmtBR(bars[i]!.to, block.format)}`)
              : value;
          },
          { trigger: 'axis', axisPointer: { type: 'shadow' } },
        ),
        grid,
        xAxis: catAxis(t, labels, false, block.axes),
        // Room for the numbers that are under a bar.
        yAxis: {
          ...valAxis(t, block.format, block.axes),
          boundaryGap: [bars.some(({ from, to }) => Math.max(from, to) <= 0) ? '14%' : 0, 0],
        },
        series: [
          {
            ...stack,
            silent: true,
            itemStyle: { color: 'transparent' },
            // Up to where a bar begins. One that crosses zero begins there.
            data: bars.map(({ from, to }) =>
              Math.sign(from) * Math.sign(to) > 0
                ? from > 0
                  ? Math.min(from, to)
                  : Math.max(from, to)
                : 0,
            ),
            markLine: {
              silent: true,
              symbol: 'none',
              animation: false,
              label: { show: false },
              lineStyle: { color: t.muted, width: 1, type: 'solid', opacity: 0.6 },
              data: block.steps.map((s, i) => [{ coord: [i, s.to] }, { coord: [i + 1, s.to] }]),
            },
          },
          {
            ...stack,
            data: bars.map(({ from, to, color }) => {
              const [low, high] = [Math.max(0, Math.min(from, to)), Math.max(0, from, to)];
              return part(high - low, color);
            }),
            label: {
              show: block.showValues === true || bars.length <= 16,
              position: 'top',
              color: t.ink2,
              fontSize: 10.5,
              formatter: ({ dataIndex: i }: { dataIndex: number }) =>
                Math.max(bars[i]!.from, bars[i]!.to) > 0 ? say(i) : '',
            },
            labelLayout: { hideOverlap: true },
          },
          {
            ...stack,
            data: bars.map(({ from, to, color }) => {
              const [low, high] = [Math.min(0, from, to), Math.min(0, Math.max(from, to))];
              return part(low - high, color);
            }),
            label: {
              show: block.showValues === true || bars.length <= 16,
              position: 'bottom',
              color: t.ink2,
              fontSize: 10.5,
              formatter: ({ dataIndex: i }: { dataIndex: number }) =>
                Math.max(bars[i]!.from, bars[i]!.to) > 0 ? '' : say(i),
            },
            labelLayout: { hideOverlap: true },
          },
        ],
      };
    }

    case 'radar': {
      const labels = block.categories.map((l) => formatLabel(l, block.labelFormat));
      const place = block.legend ?? 'auto';
      const { legend } = frame(t, block);
      return {
        ...base,
        tooltip: tooltipOf(base, ({ dataIndex }: { dataIndex: number }) => {
          const s = block.series[dataIndex]!;
          const say = money(block.unit, s.format);
          const values = gaps(s.values, s.missing);
          return lines(
            tip`${s.name}`,
            ...labels.map((label, i) => tip`${label}: <b>${say(values[i] ?? null)}</b>`),
          );
        }),
        legend,
        radar: {
          indicator: labels.map((name) => ({ name, max: block.max })),
          center: [place === 'right' ? '40%' : '50%', place === 'auto' ? '56%' : '50%'],
          radius: '64%',
          axisName: { color: t.ink2, fontSize: 11 },
          splitArea: { show: false },
          splitLine: { lineStyle: { color: t.grid } },
          axisLine: { lineStyle: { color: t.grid } },
        },
        series: [
          {
            type: 'radar',
            data: block.series.map((s) => {
              const color = col(s.color, s.name);
              return {
                name: s.name,
                value: gaps(s.values, s.missing).map((v) => v ?? '-'),
                itemStyle: { color },
                lineStyle: { color, width: 2 },
                areaStyle: { color, opacity: 0.12 },
                ...valueLabel(t, block.showValues, 'top', (v) => fmtBR(v, s.format)),
              };
            }),
          },
        ],
      };
    }

    case 'treemap':
    case 'sunburst': {
      const isMap = block.type === 'treemap';
      const total = block.nodes.reduce((sum, node) => sum + node.value, 0) || 1;
      // The children have the color of their group, each one a little lighter.
      const nodes = (list: TreeNode[], depth: number, parent?: string): Option[] =>
        list.map((node, i) => {
          const own = node.color ?? parent;
          const color =
            depth === 0 || node.color
              ? col(own, node.label)
              : mix(parent!, t.surface, 0.9 - Math.min(0.5, (i / list.length) * 0.5));
          return {
            name: formatLabel(
              node.label,
              depth === 0 ? block.labelFormat : block.levelFormats?.[depth - 1],
            ),
            value: node.value,
            itemStyle: { color },
            label: { color: inkOn(color) },
            upperLabel: { color: t.ink },
            k: node.k,
            children: node.children && nodes(node.children, depth + 1, color),
          };
        });
      const data = nodes(block.nodes, 0);
      const say = money(block.unit, block.format);
      const isDeep = block.nodes.some((node) => node.children);
      const text = ({ name, value }: { name: string; value: number }) =>
        block.showValues ? `${name}\n${fmtBR(value, block.format)}` : name;
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ({ treePathInfo, value }: { treePathInfo: Array<{ name: string }>; value: number }) => {
            const path = treePathInfo.slice(1).map((n) => n.name);
            const share = formatNumber(value / total, { kind: 'percent' });
            return tip`${path.join(' › ')}<br/><b>${say(value)}</b> (${share})`;
          },
        ),
        series: [
          isMap
            ? {
                type: 'treemap',
                name: block.title || blockTexts().total,
                data,
                top: 4,
                left: 4,
                right: 4,
                bottom: isDeep ? 28 : 4,
                roam: false,
                // A click is of the filters when the chart has some.
                nodeClick: block.nodes.some((node) => node.k) ? false : 'zoomToNode',
                breadcrumb: {
                  show: isDeep,
                  bottom: 0,
                  height: 20,
                  itemStyle: {
                    color: t.grid,
                    borderColor: t.surface,
                    textStyle: { color: t.ink2 },
                  },
                  emphasis: { itemStyle: { textStyle: { color: t.ink } } },
                },
                label: { fontSize: 11.5, formatter: text },
                // The outermost one would repeat the title of the chart.
                levels: [{ upperLabel: { show: false } }],
                upperLabel: { show: isDeep, height: 20, fontSize: 11.5 },
                itemStyle: { borderColor: t.surface, borderWidth: 1, gapWidth: 1 },
              }
            : {
                type: 'sunburst',
                data,
                radius: ['14%', '94%'],
                nodeClick: block.nodes.some((node) => node.k) ? false : 'rootToNode',
                sort: undefined,
                label: {
                  fontSize: 11,
                  minAngle: 12,
                  width: 90,
                  overflow: 'truncate',
                  formatter: text,
                },
                itemStyle: { borderColor: t.surface, borderWidth: 1.5 },
              },
        ],
      };
    }

    case 'sankey': {
      const links = block.links.map((l) => ({
        source: formatLabel(l.from, block.labelFormat),
        target: formatLabel(l.to, block.toFormat),
        value: l.value,
        k: l.k,
      }));
      const names = [...new Set(links.flatMap((l) => [l.source, l.target]))];
      const colors = categoryColors(names);
      const say = money(block.unit, block.format);
      return {
        ...base,
        tooltip: tooltipOf(base, ({ dataType, name, value, data }: SankeyTip) => {
          const what = dataType === 'edge' ? `${data.source ?? ''} → ${data.target ?? ''}` : name;
          return tip`${what}<br/><b>${say(value)}</b>`;
        }),
        series: [
          {
            type: 'sankey',
            left: 8,
            right: 120,
            top: 10,
            bottom: 10,
            nodeWidth: 14,
            draggable: false,
            emphasis: { focus: 'adjacency' },
            data: names.map((name, i) => ({ name, itemStyle: { color: col(colors[i], name) } })),
            links,
            label: { color: t.ink, fontSize: 11, width: 110, overflow: 'truncate' },
            lineStyle: { color: 'source', opacity: 0.32, curveness: 0.5 },
            itemStyle: { borderWidth: 0 },
          },
        ],
      };
    }

    case 'boxplot': {
      const labels = block.boxes.map((b) => formatLabel(b.label, block.labelFormat));
      const say = money(block.unit, block.format);
      const texts = blockTexts();
      const color = t.palette[0]!;
      return {
        ...base,
        tooltip: tooltipOf(
          base,
          ({ dataIndex, seriesType, value }: BoxTip) => {
            if (seriesType === 'scatter') {
              return tip`${labels[value[0]]!}<br/>${texts.outlier}: <b>${say(value[1])}</b>`;
            }
            const b = block.boxes[dataIndex]!;
            const rows: Array<[string, string]> = [
              [texts.high, say(b.high)],
              [texts.q3, say(b.q3)],
              [texts.median, say(b.median)],
              [texts.q1, say(b.q1)],
              [texts.low, say(b.low)],
              [texts.rows, formatNumber(b.count)],
            ];
            return lines(
              tip`${labels[dataIndex]!}`,
              ...rows.map(([name, v]) => tip`${name}: <b>${v}</b>`),
            );
          },
          { trigger: 'item' },
        ),
        grid: frame(t, { legend: 'off', axes: block.axes }).grid,
        xAxis: catAxis(t, labels, false, block.axes),
        yAxis: valAxis(t, block.format, block.axes),
        series: [
          {
            type: 'boxplot',
            boxWidth: [8, 44],
            data: block.boxes.map((b) => ({
              // With few numbers the last one that is not an outlier may be inside of the box.
              value: [Math.min(b.low, b.q1), b.q1, b.median, b.q3, Math.max(b.high, b.q3)],
              k: b.k,
            })),
            itemStyle: { color: mix(color, t.surface, 0.25), borderColor: color, borderWidth: 1.6 },
          },
          {
            type: 'scatter',
            symbolSize: 6,
            data: block.boxes.flatMap((b, i) =>
              (b.outliers ?? []).map((v) => ({ value: [i, v], k: b.k })),
            ),
            itemStyle: { color, opacity: 0.7 },
          },
        ],
      };
    }
  }
}

interface SankeyTip {
  dataType: 'node' | 'edge';
  name: string;
  value: number;
  data: { source?: string; target?: string };
}

interface BoxTip {
  dataIndex: number;
  seriesType: string;
  value: [number, number];
}
