/**
 * The cards of the studio for the server, which draws them in files and messages. It runs in
 * a JavaScript engine without a browser (backend/engine/chart), from the same `blockToOption`
 * and the same words and colors, so that both draw the same.
 */
import { looseUnit } from '@/shared/blocks/unit';
import { collapseEventMarkers, markerBudget } from '@/shared/blocks/annotations';
import { echarts } from '@/shared/blocks/echarts/core';
import { blockToOption, heightFor, isEChartable } from '@/shared/blocks/echarts/options';
import { setThemeVariables } from '@/shared/blocks/echarts/theme';
import { setBlockLocale } from '@/shared/blocks/format';
import { type Formats, setFormats } from '@/shared/formats';
import { applyCardStyle, type CardStyle } from '@/shared/blocks/card-style';
import { chartPieces, describe, notices, partial, type Piece, type Room } from './card';
import { together } from '@/shared/layout/sources';
import type { OutlineFile } from '@/shared/blocks/brazil-map';
import type { Block } from '@/shared/blocks/types';
import { createIntl } from './intl';
import type { LocaleData } from './intl-data';
import { type AskedWords, boardWords } from './words';

/** Written by the build: see vite.charts.config.ts. */
declare const __INTL__: Record<string, LocaleData>;

interface Asked {
  block: Block;
  /** Of its place in a dashboard. */
  style?: CardStyle;
  width: number;
  /** 0 is the one that the studio gives to the chart. */
  height: number;
  locale: string;
  formats?: Formats;
  /** The variables of the theme, as `--c-1`. */
  theme: Record<string, string>;
  maxPoints: number;
  room: Room;
  /** Of the widget, and of the others that go in the same chart. One that failed has no block. */
  name?: string;
  others?: Array<{ name: string; block: Block | null }> | null;
  /** Of the municipalities of a state. */
  outlines?: OutlineFile | null;
}

type Drawn =
  { pieces: Piece[]; title: string; unit: string; cells: number } | { refused: 'too_many_points' };

const sizeOf = (piece: Piece) =>
  piece.kind === 'table' ? piece.rows.length * piece.widths.length : 0;

/** With what the screen has over the card when nobody gives it a name. */
function whole(block: Block, pieces: Piece[], { rest }: Room): Drawn {
  // A table says how many rows are missing, in its own words.
  const isCut = rest !== 0 && block.type !== 'table' && block.type !== 'pivot';
  const all = [...pieces, ...notices(block), ...(isCut ? partial() : [])];
  const isNamed = block.type === 'trend' && block.variant === 'kpi';
  return {
    pieces: all,
    title: 'title' in block && !isNamed ? (block.title ?? '') : '',
    unit: block.type !== 'trend' && block.type !== 'stages' ? (looseUnit(block) ?? '') : '',
    cells: all.reduce((sum, piece) => sum + sizeOf(piece), 0),
  };
}

interface Host {
  Intl: unknown;
  /** Given by the server. */
  textWidth: (text: string, font: string) => number;
  drawCard: (asked: string) => string;
  boardWords: (asked: string) => string;
}
const host = globalThis as unknown as Host;
host.Intl = createIntl(__INTL__);

echarts.setPlatformAPI({
  measureText: ((text: string, font?: string) => ({
    width: host.textWidth(text, font ?? ''),
  })) as never,
});

function joined({ block, name = '', others }: Asked): Block {
  if (!others?.length) return block;
  const answers = others.map((one) => ({
    name: one.name,
    block: one.block ?? undefined,
    status: one.block ? 'ready' : 'error',
  }));
  return together({ name, block }, answers)?.block ?? block;
}

function draw(asked: Asked): Drawn {
  const { width, height, locale, theme, maxPoints } = asked;
  setBlockLocale(locale);
  setFormats(asked.formats);
  setThemeVariables(theme);
  const block = applyCardStyle(joined(asked), asked.style);
  if (!isEChartable(block)) {
    return whole(block, describe(block, asked.room, asked.outlines), asked.room);
  }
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
    const image: Piece = { kind: 'image', svg: chart.renderToSVGString(), ...size };
    return whole(block, chartPieces(block, image), asked.room);
  } finally {
    chart.dispose();
  }
}

host.drawCard = (asked) => JSON.stringify(draw(JSON.parse(asked) as Asked));
host.boardWords = (json) => {
  const asked = JSON.parse(json) as AskedWords & Pick<Asked, 'theme' | 'formats'>;
  // The engine draws for many organizations: the colors are always the ones of who asks.
  setThemeVariables(asked.theme);
  setBlockLocale(asked.locale);
  setFormats(asked.formats);
  return JSON.stringify(boardWords(asked));
};
