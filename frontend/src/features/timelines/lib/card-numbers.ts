// The numbers of a card that can go with an event. The server reads them again, by these names.
import type { Block, EventNumber } from '@/shared/blocks/types';

const isThere = (value: unknown): value is number =>
  typeof value === 'number' && Number.isFinite(value);

/** The ones of a card that shows a number and not a chart. */
export function cardNumbers(block: Block | undefined): EventNumber[] {
  if (block?.type === 'gauge') {
    return [{ label: '', value: block.value, format: block.format, target: block.goal?.target }];
  }
  if (block?.type !== 'kpis') return [];
  return block.items.flatMap(({ label, value, format }) => {
    const number = value.trim() === '' ? NaN : Number(value);
    return label !== '' && isThere(number) ? [{ label, value: number, format }] : [];
  });
}

/** The ones at a point of a chart, and how the server calls the point. */
export function pointNumbers(
  block: Block | undefined,
  index: number,
): { numbers: EventNumber[]; point?: string } {
  switch (block?.type) {
    case 'bar': {
      const { label, value } = block.data[index] ?? {};
      return isThere(value)
        ? { numbers: [{ label: '', value, format: block.format }], point: label }
        : { numbers: [] };
    }
    case 'trend':
      return {
        numbers: at([{ name: '', points: block.points, missing: block.missing }], index),
        point: block.xLabels?.[index],
      };
    case 'line':
    case 'area':
      return { numbers: at(block.series, index), point: block.xLabels[index] };
    case 'bars':
      return { numbers: at(block.series, index), point: block.categories[index] };
    case 'combo':
      return {
        numbers: [...at(block.bars, index), ...at(block.lines, index)],
        point: block.categories[index],
      };
    default:
      return { numbers: [] };
  }
}

interface Series {
  name: string;
  values?: number[];
  points?: number[];
  missing?: number[];
  format?: EventNumber['format'];
}

const at = (series: Series[], index: number): EventNumber[] =>
  series.flatMap(({ name, values, points, missing, format }) => {
    const value = (values ?? points)?.[index];
    return isThere(value) && !missing?.includes(index) ? [{ label: name, value, format }] : [];
  });
