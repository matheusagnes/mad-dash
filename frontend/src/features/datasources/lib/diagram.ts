/** Where each table of the schema diagram goes. No React and no texts. */
import type { SchemaColumn, SchemaTable } from '../types';

export const BOX_WIDTH = 210;
export const HEADER = 30;
export const ROW = 20;
const GAP_X = 90;
const GAP_Y = 22;
const PADDING = 12;
/** Of each table: the keys come first, and the rest is only counted. */
const MOST_ROWS = 8;

export interface Box {
  table: SchemaTable;
  rows: SchemaColumn[];
  hidden: number;
  x: number;
  y: number;
  height: number;
}

export interface Line {
  key: string;
  from: string;
  to: string;
  path: string;
}

export interface Diagram {
  boxes: Box[];
  lines: Line[];
  width: number;
  height: number;
}

/** The tables that each one points to, and only the ones that exist. */
function links(tables: SchemaTable[]) {
  const known = new Set(tables.map((table) => table.name));
  return tables.flatMap((table) =>
    table.columns.flatMap((column) =>
      column.references && known.has(column.references.table)
        ? [{ from: table.name, column: column.name, to: column.references }]
        : [],
    ),
  );
}

/** The tables with a relationship, the most connected one first. */
export function related(tables: SchemaTable[]): SchemaTable[] {
  const counts = new Map<string, number>();
  for (const link of links(tables)) {
    counts.set(link.from, (counts.get(link.from) ?? 0) + 1);
    counts.set(link.to.table, (counts.get(link.to.table) ?? 0) + 1);
  }
  return tables
    .filter((table) => counts.has(table.name))
    .sort(
      (a, b) =>
        (counts.get(b.name) ?? 0) - (counts.get(a.name) ?? 0) || a.name.localeCompare(b.name),
    );
}

/** One table and the ones that it points to, or that point to it. */
export function around(tables: SchemaTable[], name: string): SchemaTable[] {
  const near = new Set([name]);
  for (const link of links(tables)) {
    if (link.from === name) near.add(link.to.table);
    if (link.to.table === name) near.add(link.from);
  }
  return tables.filter((table) => near.has(table.name));
}

/** Who points is at the left of what it points to. */
export function draw(tables: SchemaTable[]): Diagram {
  const all = links(tables);
  const targets = new Map<string, string[]>();
  for (const link of all) {
    if (link.from !== link.to.table)
      targets.set(link.from, [...(targets.get(link.from) ?? []), link.to.table]);
  }
  // How many steps there are to the end. A circle of references stops at what is being walked.
  const depths = new Map<string, number>();
  const depth = (name: string, walked: Set<string>): number => {
    const known = depths.get(name);
    if (known !== undefined) return known;
    if (walked.has(name)) return 0;
    walked.add(name);
    let most = 0;
    for (const next of targets.get(name) ?? []) most = Math.max(most, depth(next, walked) + 1);
    walked.delete(name);
    depths.set(name, most);
    return most;
  };
  const deepest = Math.max(0, ...tables.map((table) => depth(table.name, new Set())));

  const heights: number[] = [];
  const boxes = tables.map((table): Box => {
    const pointed = new Set(
      all.filter((link) => link.to.table === table.name).map((link) => link.to.column),
    );
    const weight = (column: SchemaColumn) =>
      column.isPrimary ? 0 : column.references || pointed.has(column.name) ? 1 : 2;
    const sorted = [...table.columns].sort((a, b) => weight(a) - weight(b));
    // Every end of a line has its row.
    const keys = sorted.filter((column) => weight(column) < 2).length;
    const rows = sorted.slice(0, Math.max(MOST_ROWS, keys));
    const hidden = sorted.length - rows.length;
    const at = deepest - (depths.get(table.name) ?? 0);
    const y = heights[at] ?? PADDING;
    const height = HEADER + (rows.length + (hidden > 0 ? 1 : 0)) * ROW + 6;
    heights[at] = y + height + GAP_Y;
    return { table, rows, hidden, x: PADDING + at * (BOX_WIDTH + GAP_X), y, height };
  });

  const byName = new Map(boxes.map((box) => [box.table.name, box]));
  const middle = (box: Box, column: string) => {
    const row = box.rows.findIndex((one) => one.name === column);
    return box.y + (row < 0 ? HEADER / 2 : HEADER + row * ROW + ROW / 2);
  };
  const lines = all.map((link): Line => {
    const from = byName.get(link.from)!;
    const to = byName.get(link.to.table)!;
    const y1 = middle(from, link.column);
    const y2 = middle(to, link.to.column);
    const right = from.x + BOX_WIDTH;
    const bend = GAP_X / 2;
    const path =
      to.x > from.x
        ? `M ${right} ${y1} C ${right + bend} ${y1}, ${to.x - bend} ${y2}, ${to.x} ${y2}`
        : // The same column, itself, or back in a circle.
          `M ${right} ${y1} C ${right + bend} ${y1}, ${to.x + BOX_WIDTH + bend} ${y2}, ${to.x + BOX_WIDTH} ${y2}`;
    return { key: `${link.from}.${link.column}`, from: link.from, to: link.to.table, path };
  });

  return {
    boxes,
    lines,
    width: PADDING * 2 + (deepest + 1) * BOX_WIDTH + deepest * GAP_X + GAP_X / 2,
    height: Math.max(0, ...heights.filter(Boolean)) - GAP_Y + PADDING,
  };
}
