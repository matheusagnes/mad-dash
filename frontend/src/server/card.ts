/**
 * A card of a dashboard on a page. What the screen draws with HTML becomes a few simple
 * pieces, which the template of the server knows how to draw (backend/engine/paper). The
 * numbers, the names, the colors and the notices come from the same code as on the screen.
 */
import type { Paragraph, Run } from '@/shared/notes/read';
import { rankingLines } from '@/shared/blocks/ranking';
import { categoryColor } from '@/shared/blocks/category-color';
import {
  type Drawing,
  drawingOf,
  type OutlineFile,
  placeId,
  pinRadius,
  placeName,
  SMALL_STATES,
  STATES,
} from '@/shared/blocks/brazil-map';
import { mix, toHex } from '@/shared/blocks/color';
import type { EChartableBlock } from '@/shared/blocks/echarts/options';
import { resolveColor, resolveTheme } from '@/shared/blocks/echarts/theme';
import { withUnit } from '@/shared/blocks/unit';
import {
  canonicalValue,
  formatCompact,
  formatDate,
  formatLabel,
  formatNumber,
  formatPlain,
} from '@/shared/blocks/format';
import { gaps } from '@/shared/blocks/gaps';
import { MOST_COLOR } from '@/shared/blocks/look-props';
import { labeled } from '@/shared/blocks/names';
import { goalLines } from '@/shared/blocks/period-goal';
import { buildPivotModel, measureFormats, type PivotModelCell } from '@/shared/blocks/pivot-model';
import { rightTexts } from '@/shared/blocks/read-rows';
import { type Scale, scaleOf } from '@/shared/blocks/scale';
import { type Row, tableModel, totalOf, written } from '@/shared/blocks/table-model';
import { blockTexts, noticeText } from '@/shared/blocks/texts';
import type {
  Block,
  BlockFormat,
  Comparison,
  GanttBlock,
  KpisBlock,
  Look,
  MapBrBlock,
  MapBrDatum,
  MapPointsBlock,
  PivotBlock,
  StagesBlock,
  TableBlock,
  Tone,
  TrendBlock,
} from '@/shared/blocks/types';

export interface Words {
  text: string;
  color?: string;
  bold?: boolean;
  /** Behind the text. */
  fill?: string;
}

export interface Cell extends Words {
  right?: boolean;
  span?: number;
  tall?: number;
  /** Before the text, in its own color. */
  sign?: Words;
  /** Where a bar under the text begins and ends, from 0 to 1. */
  bar?: { from: number; to: number; color: string };
}

export interface Figure {
  label: string;
  value: string;
  color?: string;
  lines: Words[];
  svg?: string;
}

export type Piece =
  | { kind: 'image'; svg: string; width: number; height: number }
  | { kind: 'figures'; columns: number; boxed: boolean; items: Figure[] }
  | { kind: 'table'; widths: number[]; header: Cell[][]; rows: Cell[][] }
  | { kind: 'words'; words: Words };

const WHITE = '#ffffff';
const SIGNS: Record<Tone, string> = { pos: '✓', warn: '!', neg: '✗', neutral: '•' };

/** A color that somebody chose. It goes in a drawing and in a page, so nothing else may. */
const paint = (color: string | undefined, other: string) =>
  toHex(resolveColor(color, other)) ?? other;

/** Of what is said beside the numbers. The one of the charts is too light for paper. */
const faded = () => resolveTheme().tones.neutral;

const toneColor = (tone: Tone | undefined) => (tone ? resolveTheme().tones[tone] : undefined);
const lookColor = (look: Look) => toneColor(look.tone) ?? paint('var(--c-1)', '#3565e8');

/** As `.look` in shapes.css and `lookProps`. */
function looked(look: Look | null | undefined): Partial<Cell> {
  if (!look) return {};
  const color = lookColor(look);
  const share = look.strength === undefined ? 0.14 : (look.strength * MOST_COLOR) / 100;
  return {
    ...(look.tone || look.strength !== undefined ? { fill: mix(color, WHITE, share) } : {}),
    ...(look.tone && look.strength === undefined
      ? { sign: { text: SIGNS[look.tone], color } }
      : {}),
    ...(look.bar ? { bar: { from: look.bar[0], to: look.bar[1], color } } : {}),
  };
}

function chip(look: Look | undefined): Words[] {
  if (!look?.tone) return [];
  const color = lookColor(look);
  const meaning = look.label ?? blockTexts().tones[look.tone];
  return [
    { text: `${SIGNS[look.tone]} ${meaning}`, color, bold: true, fill: mix(color, WHITE, 0.14) },
  ];
}

const runsText = (runs: Run[]) => runs.map(({ text }) => text).join('');

/** What a text says, without its styles. */
function plainText(paragraphs: Paragraph[]): string {
  return paragraphs
    .flatMap((it): string[] => {
      if (it.kind === 'rule') return [];
      if (it.kind === 'code' || it.kind === 'picture') return [it.text];
      if (it.kind === 'list') return it.items.map(runsText);
      if (it.kind === 'table') {
        return [it.head, ...it.rows].map((row) => row.map(runsText).join(' · '));
      }
      return [runsText(it.runs)];
    })
    .join('\n');
}

const muted = (text: string): Words => ({ text, color: faded() });
const words = (text: string | undefined, more: Partial<Words> = {}): Piece[] =>
  text ? [{ kind: 'words', words: { text, ...more } }] : [];

function comparisons(items: Comparison[] | undefined, empty: string): Words[] {
  return (items ?? []).map((item) => {
    const arrow = item.dir ? (item.dir === 'down' ? '↓ ' : '↑ ') : '';
    const reached =
      item.reached === undefined
        ? ''
        : ` · ${formatNumber(item.reached, { kind: 'percent' })} ${blockTexts().reached}`;
    const label = item.label || (item.goal ? blockTexts().goal : '');
    return {
      text: `${label ? `${label}: ` : ''}${arrow}${canonicalValue(item) ?? empty}${reached}`,
      color: toneColor(item.tone ?? 'neutral'),
    };
  });
}

function kpis(block: KpisBlock): Piece[] {
  const empty = block.emptyText ?? '—';
  return [
    {
      kind: 'figures',
      columns: block.columns ?? Math.min(block.items.length, 4),
      boxed: block.variant === 'boxed',
      items: block.items.map((k) => ({
        label: k.label,
        value: canonicalValue(k) ?? empty,
        color: k.color ? paint(k.color, resolveTheme().ink) : undefined,
        lines: [
          ...(k.delta
            ? [
                {
                  text: `${k.dir === 'down' ? '↓' : '↑'} ${k.delta}`,
                  color: toneColor(k.dir === 'down' ? 'neg' : 'pos'),
                },
              ]
            : []),
          ...(k.sub ? [muted(k.sub)] : []),
          ...chip(k.look),
          ...comparisons(k.comparisons, empty),
        ],
      })),
    },
  ];
}

function spark(block: TrendBlock, color: string): string | undefined {
  if (block.points.length < 2 || block.spark === 'none') return undefined;
  const [width, height] = [200, 40];
  const points = gaps(block.points, block.missing);
  const known = points.filter((p) => p !== null);
  const least = Math.min(...known);
  const range = Math.max(...known) - least;
  const line = points
    .flatMap((p, i) => {
      if (p === null) return [];
      const y = range === 0 ? height / 2 : height - 2 - ((p - least) / range) * (height - 4);
      return [`${((i * width) / (points.length - 1)).toFixed(1)},${y.toFixed(1)}`];
    })
    .join(' ');
  const area =
    block.spark === 'area'
      ? `<polygon points="0,${height} ${line} ${width},${height}" fill="${color}" fill-opacity="0.15"/>`
      : '';
  return svg(
    width,
    height,
    `${area}<polyline points="${line}" fill="none" stroke="${color}" stroke-width="1.5"/>`,
  );
}

function trend(block: TrendBlock): Piece[] {
  const { deltaPct, invert } = block;
  const isFlat = deltaPct === undefined || deltaPct === 0;
  const tone: Tone = isFlat ? 'neutral' : deltaPct > 0 === !invert ? 'pos' : 'neg';
  const delta = isFlat
    ? deltaPct === undefined
      ? '—'
      : '0%'
    : `${deltaPct > 0 ? '↑ +' : '↓ '}${formatPlain(deltaPct)}%`;
  const isKpi = block.variant === 'kpi';
  const value = block.missing?.includes(block.points.length - 1)
    ? '—'
    : formatNumber(block.value, block.format);
  const accent = block.accent ? paint(block.accent, resolveTheme().ink) : undefined;
  return [
    {
      kind: 'figures',
      columns: 1,
      boxed: false,
      items: [
        {
          label: isKpi ? (block.title ?? '') : '',
          value: block.unit ? `${value} ${block.unit}` : value,
          lines: [
            { text: delta, color: toneColor(tone), bold: true },
            ...[block.label, block.caption].flatMap((text) => (text ? [muted(text)] : [])),
            ...(block.previousValue !== undefined && !isKpi
              ? [muted(formatNumber(block.previousValue, block.format))]
              : []),
            ...chip(block.look),
            ...comparisons(block.comparisons, '—'),
          ],
          svg: spark(block, accent ?? toneColor(tone)!),
        },
      ],
    },
  ];
}

/** How wide each column asks to be, from what is written in it. */
function widthsOf(header: Cell[][], rows: Cell[][], count: number): number[] {
  const longest = Array.from({ length: count }, () => 4);
  for (const row of [...header, ...rows]) {
    // A row with cells that take several places says nothing of one column.
    if (row.length !== count || row.some((cell) => (cell.span ?? 1) > 1)) continue;
    row.forEach((cell, i) => {
      longest[i] = Math.max(longest[i], Math.min(cell.text.length + (cell.sign ? 2 : 0), 40));
    });
  }
  return longest.map((length) => length + 2);
}

/** What a table on a page may have. */
export interface Room {
  cells: number;
  /** Rows that the table has and that did not come: -1 when nobody counted them. */
  rest: number;
}

const MOST_ROWS = 250;
const MOST_COLUMNS = 30;

/** A page is not a screen: what does not fit is said. The last rows, of the totals, stay. */
function fitted(
  header: Cell[][],
  rows: Cell[][],
  columns: number,
  ends: number,
  { cells, rest }: Room,
): Piece[] {
  const color = faded();
  if (columns > MOST_COLUMNS) return words(blockTexts().tooWide(columns), { color });
  const body = rows.length - ends;
  const most = Math.max(1, Math.min(MOST_ROWS, Math.floor(cells / columns)));
  const kept = rows
    .slice(0, Math.min(body, most))
    .map((row, i) =>
      row.map((cell) => (cell.tall ? { ...cell, tall: Math.min(cell.tall, most - i) } : cell)),
    );
  const cut = Math.max(0, body - most);
  const shown = [...kept, ...rows.slice(body)];
  return [
    { kind: 'table', widths: widthsOf(header, shown, columns), header, rows: shown },
    ...(cut > 0 || rest !== 0
      ? words(blockTexts().moreRows(rest < 0 ? null : cut + rest), { color })
      : []),
  ];
}

function table(block: TableBlock, room: Room): Piece[] {
  const { cols, totals, groups, showGrand } = tableModel(block, block.sums !== undefined);
  const looks = new Map(block.looks?.map((l) => [l.col, l.cells]));
  const row = (values: Row, index: number): Cell[] =>
    cols.map((c) => {
      const value = values[c.key];
      const badge = typeof value === 'object' && value !== null ? toneColor(value.tone) : undefined;
      return {
        text: written(value, c),
        right: c.align === 'right',
        bold: c.strong,
        ...(badge ? { color: badge } : {}),
        ...looked(looks.get(c.key)?.[index]),
      };
    });
  const total = (
    label: string,
    of: Row[],
    known?: Record<string, number>,
    sums?: Record<string, number>,
  ) =>
    cols.map((c, i): Cell => {
      const value = i > 0 && totals.includes(c.key) ? totalOf(c, of, sums, known) : undefined;
      return {
        text: i === 0 ? label : value === undefined ? '' : formatNumber(value, c.format),
        right: c.align === 'right',
        bold: true,
      };
    });

  const header = [
    cols.map((c): Cell => ({ text: c.label, right: c.align === 'right', bold: true })),
  ];
  const rows = groups
    ? groups.flatMap((group) => [
        [
          {
            text: `${group.name} (${group.rows.length})`,
            bold: true,
            span: cols.length,
            fill: '#f1f3f7',
          },
        ],
        ...group.rows.map((values, i) => row(values, group.indices[i])),
        ...(totals.length > 0 && group.rows.length > 1 && !block.sums
          ? [
              total(
                'Subtotal',
                group.rows,
                block.subtotalRows?.find((known) => known.group === group.label)?.values,
              ),
            ]
          : []),
      ])
    : block.rows.map(row);
  if (showGrand) rows.push(total('Total', block.rows, block.totalRow, block.sums));
  return [
    ...fitted(header, rows, cols.length, showGrand ? 1 : 0, room),
    ...words(block.note, { color: faded() }),
  ];
}

function pivot(block: PivotBlock, room: Room): Piece[] {
  const model = buildPivotModel(block);
  const formats = measureFormats(block);
  const isValue = ({ kind }: PivotModelCell) => kind.endsWith('value');
  const cell = (c: PivotModelCell): Cell => ({
    text:
      c.text !== undefined
        ? formatLabel(c.text, c.format)
        : c.value == null
          ? ''
          : formatNumber(c.value, formats.get(c.measure ?? '')),
    right: isValue(c) || c.kind === 'totalhead' || (c.kind !== 'corner' && !!c.measure),
    bold: !['value', 'rowhead'].includes(c.kind),
    ...(c.colSpan > 1 ? { span: c.colSpan } : {}),
    ...(c.rowSpan > 1 ? { tall: c.rowSpan } : {}),
    ...looked(c.look),
  });
  const header = model.headerRows.map((row) => row.map(cell));
  const rows = [...model.bodyRows.map((row) => row.cells), ...model.footerRows].map((row) =>
    row.map(cell),
  );
  return fitted(header, rows, model.colCount, model.footerRows.length, room);
}

/** Rows of a label and a value, for the lists. */
function pairs(rows: Cell[][], widths?: number[]): Piece[] {
  return [
    { kind: 'table', widths: widths ?? widthsOf([], rows, rows[0]?.length ?? 1), header: [], rows },
  ];
}

function stages(block: StagesBlock): Piece[] {
  const most = Math.max(...block.steps.map((s) => s.value), 0);
  return pairs(
    block.steps.flatMap((step, i) => {
      const from =
        block.widthMode === 'value' ? 0 : Math.min((i * (block.indentPct ?? 8)) / 100, 0.9);
      const to =
        block.widthMode === 'value' ? (most > 0 ? Math.max(0.06, step.value / most) : 1) : 1;
      const color = paint(step.color, paint('var(--c-1)', '#3565e8'));
      const said = block.annotations?.find((a) => a.after === i);
      const glyph = said?.dir ? (said.dir === 'up' ? '↑ ' : '↓ ') : '';
      const value =
        said &&
        (said.kind === 'delta'
          ? formatNumber(said.value, said.format ?? block.format)
          : `${formatPlain(said.value)}%`);
      return [
        [
          { text: step.label, bar: { from, to, color } },
          {
            text: withUnit(
              formatNumber(step.value, step.format ?? block.format),
              block.unit,
              step.format ?? block.format,
            ),
            right: true,
            bold: true,
            color: toneColor(step.tone),
          },
        ],
        ...(said
          ? [
              [
                {
                  text: `${glyph}${value}${said.note ? ` ${said.note}` : ''}`,
                  span: 2,
                  color: toneColor(said.tone ?? 'neutral'),
                },
              ],
            ]
          : []),
      ];
    }),
  );
}

const ESCAPES: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' };
const xml = (text: string) => text.replace(/[&<>"]/g, (c) => ESCAPES[c]);

const svg = (width: number, height: number, body: string, view = `0 0 ${width} ${height}`) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="${view}">${body}</svg>`;

function label(x: number, y: number, text: string, size: number, more = ''): string {
  const { font, ink } = resolveTheme();
  const color = more.includes('fill=') ? '' : ` fill="${ink}"`;
  return `<text x="${x}" y="${y}" font-family="${xml(font)}" font-size="${size}"${color} ${more}>${xml(text)}</text>`;
}

/** Where the colors of a scale go from and to. As ScaleLegend. */
function scale({ cells, hasGaps }: Scale, format: BlockFormat | undefined): Piece[] {
  if (cells.length === 0) return [];
  const sorted = [...cells].sort((a, b) => a.value - b.value);
  const [least, most] = [sorted[0], sorted[sorted.length - 1]];
  const color = paint('var(--c-1)', '#3565e8');
  const leastTone = least.shade?.tone ?? (most.shade?.tone === 'pos' ? 'neg' : 'pos');
  const mostTone = most.shade?.tone ?? (least.shade?.tone === 'neg' ? 'pos' : 'neg');
  const stops = cells.some((cell) => cell.shade?.tone)
    ? [toneColor(leastTone)!, WHITE, toneColor(mostTone)!]
    : [mix(color, WHITE, 0.12), color];
  const { muted: ink } = resolveTheme();
  const body =
    `<defs><linearGradient id="g">${stops
      .map((c, i) => `<stop offset="${i / (stops.length - 1)}" stop-color="${c}"/>`)
      .join('')}</linearGradient></defs>` +
    label(110, 11, formatNumber(least.value, format), 10, `text-anchor="end" fill="${ink}"`) +
    '<rect x="116" y="4" width="96" height="8" rx="4" fill="url(#g)"/>' +
    label(218, 11, formatNumber(most.value, format), 10, `fill="${ink}"`) +
    (hasGaps
      ? `<rect x="320" y="3" width="12" height="9" rx="2" fill="none" stroke="${ink}" stroke-dasharray="2 1.5"/>` +
        label(337, 11, blockTexts().noData, 10, `fill="${ink}"`)
      : '');
  return [{ kind: 'image', svg: svg(440, 16, body), width: 440, height: 16 }];
}

/** How many places are written under a map of municipalities, whose names nobody can point at. */
const LARGEST = 12;

function map(block: MapBrBlock, drawing: Drawing): Piece[] {
  const byId = new Map(block.data.map((d) => [placeId(d), d]));
  const { muted: line, ink } = resolveTheme();
  const outlines = drawing.places.map(({ id, path }) => {
    const place = byId.get(id);
    if (!path) return '';
    const share = (12 + 88 * (place?.shade?.strength ?? 0)) / 100;
    const fill = place ? mix(lookColor(place.shade ?? {}), WHITE, share) : '#f4f5f8';
    return `<path d="${path}" fill="${fill}" stroke="${line}" stroke-width="0.7"${place ? '' : ' stroke-dasharray="3 2"'}/>`;
  });
  const names = drawing.places.flatMap(({ id, name, at }) => {
    if (!at) return [];
    const place = byId.get(id);
    const lines = [name, ...(place ? [formatCompact(place.value, block.format)] : [])];
    return lines.flatMap((text, i) => {
      const style = `text-anchor="middle" font-weight="${i ? 500 : 600}"`;
      const halo = `${style} fill="${WHITE}" stroke="${WHITE}" stroke-width="3" stroke-linejoin="round"`;
      // The outline goes under the letters: not every program knows `paint-order`.
      return [
        label(at[0], at[1] + i * 15, text, 13, halo),
        label(at[0], at[1] + i * 15, text, 13, `${style} fill="${ink}"`),
      ];
    });
  });
  const [, , width, height] = drawing.view.split(' ').map(Number);
  const say = (place: MapBrDatum) =>
    `${placeName(place)} ${formatCompact(place.value, block.format)}`;
  const written = block.region
    ? `${blockTexts().largest} ${[...block.data]
        .sort((a, b) => b.value - a.value)
        .slice(0, LARGEST)
        .map(say)
        .join(' · ')}`
    : block.data
        .filter((place) => SMALL_STATES.has(placeId(place)))
        .map(say)
        .join(' · ');
  return [
    {
      kind: 'image',
      svg: svg(width, height, outlines.concat(names).join(''), drawing.view),
      width,
      height,
    },
    ...words(written, { color: faded() }),
    ...scale(
      { cells: block.data, hasGaps: block.data.length < drawing.places.length },
      block.format,
    ),
  ];
}

/** Pins, or squares with the ones that are close, with the largest ones in words. */
function points(block: MapPointsBlock, drawing: Drawing): Piece[] {
  const { muted: line } = resolveTheme();
  const [, , width, height] = drawing.view.split(' ').map(Number);
  const most = Math.max(0, ...block.pins.map((pin) => pin.value ?? 0));
  const ground = drawing.places.map(
    ({ path }) => path && `<path d="${path}" fill="#f4f5f8" stroke="${line}" stroke-width="0.7"/>`,
  );
  const drawnPins = block.pins.map(({ x, y, value, shade }) => {
    const color = lookColor({ tone: shade?.tone });
    if (block.side === undefined)
      return `<circle cx="${x}" cy="${y}" r="${(width * pinRadius(value, most)).toFixed(1)}" fill="${color}" fill-opacity="0.65" stroke="${WHITE}"/>`;
    const fill = mix(color, WHITE, (12 + 88 * (shade?.strength ?? 0)) / 100);
    return `<rect x="${x}" y="${y}" width="${block.side}" height="${block.side}" fill="${fill}"/>`;
  });
  const cells = block.pins.flatMap(({ label: name, value, count, shade }) => {
    const n = value ?? count;
    return n === undefined ? [] : [{ name, value: n, shade }];
  });
  const largest = [...cells]
    .sort((a, b) => b.value - a.value)
    .slice(0, LARGEST)
    .map(({ name, value }) => `${name} ${formatCompact(value, block.format)}`);
  return [
    {
      kind: 'image',
      svg: svg(width, height, ground.concat(drawnPins).join(''), drawing.view),
      width,
      height,
    },
    ...(largest.length > 0 && block.side === undefined
      ? words(`${blockTexts().largest} ${largest.join(' · ')}`, { color: faded() })
      : []),
    ...(block.side !== undefined && cells.length > 0
      ? scale({ cells, hasGaps: false }, block.format)
      : []),
  ];
}

const DAY = 86_400_000;

function gantt(block: GanttBlock): Piece[] {
  const at = (day: string) => Date.parse(`${day}T00:00:00Z`);
  const start = at(block.from);
  const width = at(block.to) + DAY - start;
  const say = (day: string) => formatDate(day, 'medium') ?? day;
  return pairs(
    block.tasks
      .map((task) => ({
        label: task.group ? `${task.label} · ${task.group}` : task.label,
        from: (at(task.start) - start) / width,
        to: task.end ? (at(task.end) + DAY - start) / width : 1,
        color: paint(task.color ?? categoryColor(task.group ?? task.label), '#3565e8'),
        when: `${say(task.start)} – ${task.end ? say(task.end) : blockTexts().openEnd}`,
      }))
      .map(({ label: text, from, to, color, when }): Cell[] => [
        { text },
        { text: when },
        { text: '', bar: { from, to, color } },
      ]),
    [3, 3, 8],
  );
}

function outlineOf(block: MapBrBlock | MapPointsBlock, outlines?: OutlineFile | null): Drawing {
  const file = block.drawing ?? outlines;
  return file ? drawingOf(file) : STATES;
}

/** What the screen does not draw with a chart. */
function drawn(block: Block, room: Room, outlines?: OutlineFile | null): Piece[] {
  switch (block.type) {
    case 'kpis':
      return kpis(block);
    case 'trend':
      return trend(block);
    case 'table':
      return table(block, room);
    case 'pivot':
      return pivot(block, room);
    case 'stages':
      return stages(block);
    case 'map_br':
      return map(block, outlineOf(block, outlines));
    case 'map_points':
      return points(block, outlineOf(block, outlines));
    case 'gantt':
      return gantt(block);
    case 'progress':
      return pairs(
        block.items.map((it): Cell[] => {
          const to = Math.max(0, Math.min(1, it.max ? it.value / it.max : it.value / 100));
          const value = it.max
            ? `${formatNumber(it.value, block.format)} / ${formatNumber(it.max, block.format)}`
            : `${Math.round(to * 100)}%`;
          const color = toneColor(it.tone) ?? paint('var(--c-1)', '#3565e8');
          return [
            { text: it.label, bar: { from: 0, to, color } },
            { text: it.sub ?? value, right: true },
          ];
        }),
      );
    case 'list': {
      if (block.template) {
        return pairs(rankingLines(block).map((lines): Cell[] => [{ text: plainText(lines) }]));
      }
      const right = rightTexts(block);
      return pairs(
        block.items.map((it, i): Cell[] => [
          { text: it.sub ? `${it.title}\n${it.sub}` : it.title },
          { text: right[i] ?? '', right: true },
          { text: it.badge?.label ?? '', right: true, color: toneColor(it.badge?.tone) },
        ]),
      );
    }
    case 'timeline':
      return pairs(
        block.items.map((it): Cell[] => [
          { text: it.time ?? '', color: faded() },
          { text: it.sub ? `${it.title}\n${it.sub}` : it.title, color: toneColor(it.tone) },
        ]),
      );
    case 'detail':
      return pairs(
        block.items.map((it): Cell[] => [
          { text: it.label, color: faded() },
          { text: it.value, color: toneColor(it.tone), bold: true },
        ]),
      );
    case 'badges':
      return words(block.items.map((it) => it.label).join(' · '));
    case 'callout':
      return [...words(block.title, { bold: true }), ...words(block.text)];
    default:
      return [];
  }
}

/** A chart with what the screen writes around it. As ChartBlock. */
export function chartPieces(block: EChartableBlock, image: Piece): Piece[] {
  const colors = scaleOf(block);
  return [
    ...(block.type === 'gauge'
      ? goalLines(block).flatMap(({ text, tone }) => words(text, { color: toneColor(tone) }))
      : []),
    image,
    ...(colors ? scale(colors, 'format' in block ? block.format : undefined) : []),
  ];
}

export const describe = (block: Block, room: Room, outlines?: OutlineFile | null): Piece[] =>
  drawn(labeled(block), room, outlines);

export const partial = () => words(blockTexts().partial, { color: faded() });

export const notices = (block: Block): Piece[] =>
  'notices' in block
    ? (block.notices ?? []).flatMap((notice) =>
        words(noticeText(notice) ?? undefined, { color: faded() }),
      )
    : [];
