// Labels that arrive as numbers standing for a name: 1 for Monday, or 20 for the
// range from 20 to 30. The server keeps the number, which sorts and is the same in
// every language, and says what it is in `labelFormat`. The charts write each label
// as they draw it; here is a whole block at once, for what is not a chart and for files.

import { formatLabel, getBlockLocale, isNameFormat } from './format';
import type { Block, BlockFormat, TreeNode } from './types';

type Format = BlockFormat | null | undefined;
type Write = (label: string, format: Format) => string;

/** Of a name as "1 · Orders", only what comes first is a value of the data. */
export function nameSeries<T extends { name: string }>(
  items: T[],
  format: Format,
  write: Write = formatLabel,
): T[] {
  if (!format) return items;
  return items.map((item) => {
    const [value = '', ...rest] = item.name.split(' · ');
    return { ...item, name: [write(value, format), ...rest].join(' · ') };
  });
}

function rewrite(block: Block, write: Write): Block {
  if (block.type === 'pivot') {
    const path = (headers: string[], formats: typeof block.rowFormats) =>
      headers.map((header, depth) => write(header, formats?.[depth]));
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
  const labelFormat = 'labelFormat' in block ? block.labelFormat : undefined;
  const name = (label: string) => write(label, labelFormat);
  const series = <T extends { name: string }>(items: T[]): T[] =>
    nameSeries(items, 'seriesFormat' in block ? block.seriesFormat : undefined, write);
  const each = <T extends { label: string }>(items: T[]): T[] =>
    items.map((item) => ({ ...item, label: name(item.label) }));

  switch (block.type) {
    case 'bar':
    case 'donut':
    case 'pie':
      return { ...block, data: each(block.data) } as Block;
    case 'funnel':
    case 'stages':
    case 'waterfall':
      return { ...block, steps: each<{ label: string }>(block.steps) } as Block;
    case 'boxplot':
      return { ...block, boxes: each(block.boxes) };
    case 'progress':
      return { ...block, items: each(block.items) };
    case 'list':
      return { ...block, items: block.items.map((item) => ({ ...item, title: name(item.title) })) };
    case 'combo':
      return { ...block, categories: block.categories.map(name) };
    case 'bars':
    case 'radar':
      return { ...block, categories: block.categories.map(name), series: series(block.series) };
    case 'line':
    case 'area':
      return { ...block, xLabels: block.xLabels.map(name), series: series(block.series) } as Block;
    case 'trend':
      return { ...block, xLabels: block.xLabels?.map(name) };
    case 'heatmap':
      return {
        ...block,
        xLabels: block.xLabels.map(name),
        yLabels: block.yLabels.map((label) => write(label, block.yFormat)),
      };
    case 'scatter':
      return {
        ...block,
        points: block.points.map((p) =>
          p.label === undefined ? p : { ...p, label: name(p.label) },
        ),
      };
    case 'treemap':
    case 'sunburst': {
      const nodes = (list: TreeNode[], format: Format, depth: number): TreeNode[] =>
        list.map((node) => ({
          ...node,
          label: write(node.label, format),
          children: node.children && nodes(node.children, block.levelFormats?.[depth], depth + 1),
        }));
      return { ...block, nodes: nodes(block.nodes, labelFormat, 0) };
    }
    case 'sankey':
      return {
        ...block,
        links: block.links.map((link) => ({
          ...link,
          from: name(link.from),
          to: write(link.to, block.toFormat),
        })),
      };
    default:
      return block;
  }
}

/** The same block for the same one, so that nothing is drawn again for no reason. */
function remembered(write: Write): <B extends Block>(block: B) => B {
  const written = new WeakMap<Block, { locale: string; block: Block }>();
  return <B extends Block>(block: B): B => {
    const locale = getBlockLocale();
    const known = written.get(block);
    if (known?.locale === locale) return known.block as B;
    const result = rewrite(block, write);
    written.set(block, { locale, block: result });
    return result as B;
  };
}

/** The block with the names of its numbers, and the dates as they came: for rows and files. */
export const named = remembered((label, format) =>
  isNameFormat(format) ? formatLabel(label, format) : label,
);

/** The block with every label as the reader sees it. */
export const labeled = remembered(formatLabel);
