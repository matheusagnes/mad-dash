/** A list whose items are written as its author chose, in Markdown with marks for the columns. */
import { readMarkdown, type Paragraph } from '../notes/read';
import { formatLabel, formatNumber } from './format';
import type { ListBlock } from './types';

const MARK = /\{\{\s*([^{}]+?)\s*\}\}/g;
const FIELD = /\{\{f(\d+)\}\}/g;

/**
 * The template with marks that no style takes for its own, since a column may have any name, and
 * what fills them for an item. The values go in after the text was read, so none is a style.
 */
export function rankingOf(block: ListBlock) {
  const fields = block.fields ?? [];
  const template = (block.template ?? '').replace(MARK, (mark, name: string) => {
    if (name === '#') return `{{f${fields.length}}}`;
    const at = fields.findIndex(({ key }) => key === name);
    return at < 0 ? mark : `{{f${at}}}`;
  });
  const fillOf = (item: number) => (text: string) =>
    text.replace(FIELD, (_, at: string) => {
      const index = Number(at);
      if (index === fields.length) return formatNumber(item + 1);
      const value = block.items[item]?.values?.[index];
      const format = fields[index]?.format;
      if (value === null || value === undefined) return '–';
      return typeof value === 'number'
        ? formatNumber(value, format)
        : formatLabel(String(value), format);
    });
  return { template, fillOf };
}

/** Each item as the paragraphs of a text. */
export function rankingLines(block: ListBlock): Paragraph[][] {
  const { template, fillOf } = rankingOf(block);
  return block.items.map((_, i) => readMarkdown(template, fillOf(i)));
}
