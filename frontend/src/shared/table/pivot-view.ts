/** What a reader does with a pivot: where its fields go, and which of its numbers are there. */
import type { PivotBlock } from '../blocks/types';
import type { PivotOrder } from './reading';
import { type TableView, visible } from './view';

export interface PivotFields {
  rows: PivotField[];
  cols: PivotField[];
}

export interface PivotField {
  /** Its number in the pivot of the author. */
  place: number;
  label: string;
}

/** The most fields of each side, as the server has it. */
export const MOST = { rows: 3, cols: 2 };

export function fieldsOf(block: PivotBlock, order: PivotOrder | undefined): PivotFields {
  const place = order ? [...order.rows, ...order.cols] : undefined;
  const named = (labels: string[], from: number) =>
    labels.map((label, i) => ({ place: place?.[from + i] ?? from + i, label }));
  return { rows: named(block.rowFields, 0), cols: named(block.colFields, block.rowFields.length) };
}

export function orderOf({ rows, cols }: PivotFields): PivotOrder {
  return { rows: rows.map(({ place }) => place), cols: cols.map(({ place }) => place) };
}

/** Moves a field so many places in its side. */
export function nudged(fields: PivotFields, side: keyof PivotFields, at: number, by: number) {
  const list = [...fields[side]];
  const [field] = list.splice(at, 1);
  list.splice(at + by, 0, field);
  return { ...fields, [side]: list };
}

export function toOtherSide(fields: PivotFields, side: keyof PivotFields, at: number): PivotFields {
  const other = side === 'rows' ? 'cols' : 'rows';
  const field = fields[side][at];
  return {
    ...fields,
    [side]: fields[side].filter((one) => one !== field),
    [other]: [...fields[other], field],
  };
}

export const swapped = ({ rows, cols }: PivotFields): PivotFields => ({ rows: cols, cols: rows });

/** Whether the server takes a pivot with these fields. */
export const isPossible = ({ rows, cols }: PivotFields): boolean =>
  rows.length > 0 && rows.length <= MOST.rows && cols.length <= MOST.cols;

/** The same pivot with the numbers that the reader wants, in their order. */
export function measured(block: PivotBlock, view: TableView): PivotBlock {
  const measures = visible(block.measures, view);
  const places = measures.map((measure) => block.measures.indexOf(measure));
  if (places.length === block.measures.length && places.every((place, i) => place === i))
    return block;
  const count = block.measures.length;
  const pick = <T>(line: T[]): T[] =>
    Array.from({ length: line.length / count }, (_, group) =>
      places.map((place) => line[group * count + place]),
    ).flat();
  return {
    ...block,
    measures,
    cells: block.cells.map(pick),
    looks: block.looks?.map((line) => (line ? pick(line) : line)),
    rowTotals: block.rowTotals?.map(pick),
    colTotals: block.colTotals && pick(block.colTotals),
    grandTotal: block.grandTotal && pick(block.grandTotal),
    rowSubtotals: block.rowSubtotals?.map((line) => ({
      ...line,
      cells: pick(line.cells),
      total: line.total && pick(line.total),
    })),
  };
}
