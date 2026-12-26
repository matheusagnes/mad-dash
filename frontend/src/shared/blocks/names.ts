// Labels that arrive as numbers standing for a name: 1 for Monday, or 20 for the
// range from 20 to 30. The server keeps the number, which sorts and is the same in
// every language, and says what it is in `labels`. Here it becomes text, once, for
// every chart, table and exported file.

import { formatNumber, getBlockLocale } from './format';
import type { Block, BlockFormat, PivotBlock } from './types';

const written = new WeakMap<Block, { locale: string; block: Block }>();

/** The label as the reader sees it. What is not a number (an empty group) stays. */
function nameOf(label: string, format: BlockFormat | null | undefined): string {
  if (!format || label.trim() === '' || !Number.isFinite(Number(label))) return label;
  return formatNumber(Number(label), format);
}

function namedPivot(block: PivotBlock): PivotBlock {
  const path = (headers: string[], formats: PivotBlock['rowFormats']) =>
    headers.map((header, depth) => nameOf(header, formats?.[depth]));
  return {
    ...block,
    rowHeaders: block.rowHeaders.map((headers) => path(headers, block.rowFormats)),
    colHeaders: block.colHeaders.map((headers) => path(headers, block.colFormats)),
    rowSubtotals: block.rowSubtotals?.map((subtotal) => ({
      ...subtotal,
      path: path(subtotal.path, block.rowFormats),
    })),
  };
}

function rewrite(block: Block): Block {
  if (block.type === 'pivot') {
    return block.rowFormats || block.colFormats ? namedPivot(block) : block;
  }
  if (!('labels' in block) || !block.labels) return block;
  const { labels } = block;
  const name = (label: string) => nameOf(label, labels);
  const each = <T extends { label: string }>(items: T[]): T[] =>
    items.map((item) => ({ ...item, label: name(item.label) }));

  switch (block.type) {
    case 'bar':
    case 'donut':
      return { ...block, data: each(block.data) } as Block;
    case 'funnel':
    case 'stages':
      return { ...block, steps: each(block.steps) } as Block;
    case 'progress':
      return { ...block, items: each(block.items) };
    case 'list':
      return { ...block, items: block.items.map((item) => ({ ...item, title: name(item.title) })) };
    case 'bars':
    case 'combo':
      return { ...block, categories: block.categories.map(name) };
    case 'line':
    case 'area':
      return { ...block, xLabels: block.xLabels.map(name) };
    case 'trend':
      return { ...block, xLabels: block.xLabels?.map(name) };
    default:
      return block;
  }
}

/** The block with its labels in the language of the reader. */
export function named<B extends Block>(block: B): B {
  const locale = getBlockLocale();
  const known = written.get(block);
  if (known?.locale === locale) return known.block as B;
  const result = rewrite(block);
  written.set(block, { locale, block: result });
  return result as B;
}
