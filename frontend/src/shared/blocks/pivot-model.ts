// Pure PivotBlock → table model for the hand-rolled pivot renderer.
//
// All aggregation (cells, subtotals, totals) happened server-side in
// engine/block — this module ONLY lays the dense matrix out as header/body/
// footer rows with row/col spans. Never re-aggregate here: subtotals for avg
// and countDistinct cannot be derived from the visible cells.
//
// Layout (classic pivot):
//   sticky-left columns = rowFields (one per depth)
//   header rows        = one per colField (+ a measures row when multi-measure
//                        or when there are no colFields at all)
//   body rows          = data rows with rowSpan-merged row headers, with
//                        server-provided subtotal rows interleaved (Excel
//                        style: "X Total" starts at the subtotal's depth and
//                        ancestor header cells keep spanning)
//   footer rows        = column totals + grand total, when provided

import { columnFormat, formatLabel } from './format';
import type { BlockFormat, Look, PivotBlock } from './types';

export type PivotCellKind =
  | 'corner' // row-field label in the header
  | 'colgroup' // column-axis header cell
  | 'measure' // measure label header cell
  | 'totalhead' // "Total" column header
  | 'rowhead' // row-axis header cell in the body
  | 'value' // data cell
  | 'subtotal-label'
  | 'subtotal-value'
  | 'total-label'
  | 'total-value';

export interface PivotModelCell {
  kind: PivotCellKind;
  /** Header/label cells carry text… */
  text?: string;
  /** …value cells carry the raw number (null = empty intersection). */
  value?: number | null;
  colSpan: number;
  rowSpan: number;
  /** Sticky-left column index for row-header/label cells (0-based). */
  depth?: number;
  rowPath?: string[];
  colPath?: string[];
  measure?: string;
  /** How the text of a header is written. */
  format?: BlockFormat | null;
  look?: Look | null;
  /** Whether the rows inside of this header are on the screen. Undefined when it has none. */
  isOpen?: boolean;
}

export interface PivotModelRow {
  kind: 'data' | 'subtotal';
  cells: PivotModelCell[];
}

export interface PivotModel {
  headerRows: PivotModelCell[][];
  bodyRows: PivotModelRow[];
  footerRows: PivotModelCell[][];
  /** Number of sticky row-header columns (= rowFields.length). */
  stickyCols: number;
  /** Total physical column count of the table. */
  colCount: number;
}

/** How each measure is written, by key: the same way in all the cells and totals. */
export function measureFormats(block: PivotBlock): Map<string, BlockFormat | undefined> {
  const rows = [
    ...block.cells,
    ...(block.rowTotals ?? []),
    ...(block.rowSubtotals ?? []).flatMap((s) => [s.cells, s.total ?? []]),
    block.colTotals ?? [],
    block.grandTotal ?? [],
  ];
  const M = block.measures.length;
  return new Map(
    block.measures.map((m, i) => [
      m.key,
      columnFormat(
        rows.flatMap((row) => row.filter((_, at) => at % M === i)),
        m.format,
      ),
    ]),
  );
}

const cell = (c: Partial<PivotModelCell> & { kind: PivotCellKind }): PivotModelCell => ({
  colSpan: 1,
  rowSpan: 1,
  ...c,
});

function samePrefix(a: string[], b: string[], len: number): boolean {
  for (let i = 0; i < len; i++) if (a[i] !== b[i]) return false;
  return true;
}

/** Names a group of rows, to tell the closed ones. */
export const groupKey = (path: string[]): string => JSON.stringify(path);

export function buildPivotModel(
  block: PivotBlock,
  closed: ReadonlySet<string> = new Set(),
): PivotModel {
  const R = block.rowFields.length;
  const C = block.colFields.length;
  const measures = block.measures;
  const M = measures.length;
  // Degenerate 0-col pivot: exactly one implicit empty column group.
  const groups = block.colHeaders.length ? block.colHeaders : [[]];
  const G = groups.length;
  const hasRowTotals =
    block.rowTotals !== undefined && block.rowTotals.length === block.rowHeaders.length;
  const colCount = R + G * M + (hasRowTotals ? M : 0);

  /* ── header rows ─────────────────────────────────────────── */
  // A dedicated measures row exists when multi-measure, or when there are no
  // colFields at all (something must label the value columns).
  const hasMeasureRow = M > 1 || C === 0;
  const headerRowCount = C + (hasMeasureRow ? 1 : 0); // always ≥ 1
  const headerRows: PivotModelCell[][] = Array.from({ length: headerRowCount }, () => []);

  // Corner: one sticky cell per rowField, spanning every header row.
  for (let d = 0; d < R; d++) {
    headerRows[0].push(
      cell({ kind: 'corner', text: block.rowFields[d], rowSpan: headerRowCount, depth: d }),
    );
  }

  // Column-axis rows: run-length group adjacent equal prefixes at each depth.
  for (let d = 0; d < C; d++) {
    for (let g = 0; g < G; g++) {
      if (g > 0 && samePrefix(groups[g], groups[g - 1], d + 1)) {
        headerRows[d].at(-1)!.colSpan += M;
        continue;
      }
      const leaf = !hasMeasureRow && d === C - 1;
      headerRows[d].push(
        cell({
          kind: 'colgroup',
          text: groups[g][d],
          format: block.colFormats?.[d],
          colSpan: M,
          colPath: groups[g].slice(0, d + 1),
          // Single-measure leaf: the leaf header IS the value-column header.
          measure: leaf ? measures[0].key : undefined,
        }),
      );
    }
  }

  // Measures row (last header row) — one labeled cell per group × measure.
  if (hasMeasureRow) {
    const row = headerRows[headerRowCount - 1];
    for (let g = 0; g < G; g++) {
      for (const m of measures) {
        row.push(cell({ kind: 'measure', text: m.label, colPath: groups[g], measure: m.key }));
      }
    }
  }

  // Row-totals column header.
  if (hasRowTotals) {
    if (M === 1) {
      headerRows[0].push(
        cell({
          kind: 'totalhead',
          text: 'Total',
          rowSpan: headerRowCount,
          measure: measures[0].key,
        }),
      );
    } else if (C > 0) {
      headerRows[0].push(cell({ kind: 'totalhead', text: 'Total', colSpan: M, rowSpan: C }));
      const row = headerRows[headerRowCount - 1];
      for (const m of measures) row.push(cell({ kind: 'measure', text: m.label, measure: m.key }));
    } else {
      // C === 0 with multi-measure: the single header row carries labeled totals.
      const row = headerRows[headerRowCount - 1];
      for (const m of measures)
        row.push(cell({ kind: 'totalhead', text: `Total — ${m.label}`, measure: m.key }));
    }
  }

  /* ── body rows ───────────────────────────────────────────── */
  const subtotalByPath = new Map<string, NonNullable<PivotBlock['rowSubtotals']>[number]>();
  for (const st of block.rowSubtotals ?? []) subtotalByPath.set(groupKey(st.path), st);

  const bodyRows: PivotModelRow[] = [];
  // The currently "open" (spanning) row-header cell per depth; grows rowSpan
  // as physical rows it covers are appended.
  const open: Array<PivotModelCell | null> = Array.from({ length: R }, () => null);
  const nRows = Math.min(block.rowHeaders.length, block.cells.length);

  const valueCells = (
    values: Array<number | null>,
    rowPath: string[],
    kind: 'value' | 'subtotal-value',
    looks?: Array<Look | null>,
  ): PivotModelCell[] => {
    const out: PivotModelCell[] = [];
    for (let g = 0; g < G; g++) {
      for (let m = 0; m < M; m++) {
        out.push(
          cell({
            kind,
            value: values[g * M + m] ?? null,
            look: looks?.[g * M + m],
            rowPath,
            colPath: groups[g],
            measure: measures[m].key,
          }),
        );
      }
    }
    return out;
  };

  for (let i = 0; i < nRows; i++) {
    const path = block.rowHeaders[i];
    const cells: PivotModelCell[] = [];
    let shut = 1;
    while (shut < R && !closed.has(groupKey(path.slice(0, shut)))) shut++;
    const isShut = shut < R;
    // The first row of a closed group is there for all of them.
    const isFirst = i === 0 || !samePrefix(path, block.rowHeaders[i - 1], shut);

    // Row-header cells: start a new cell where the prefix changes, otherwise
    // grow the open cell's span to cover this physical row.
    for (let d = 0; d < (isShut ? shut - 1 : R) && (!isShut || isFirst); d++) {
      const openCell = open[d];
      if (i > 0 && openCell && samePrefix(path, block.rowHeaders[i - 1], d + 1)) {
        openCell.rowSpan += 1;
      } else {
        const rh = cell({
          kind: 'rowhead',
          text: path[d],
          format: block.rowFormats?.[d],
          depth: d,
          rowPath: path.slice(0, d + 1),
          isOpen: d < R - 1 ? true : undefined,
        });
        cells.push(rh);
        open[d] = rh;
      }
    }

    if (isShut && isFirst) {
      const group = path.slice(0, shut);
      const total = subtotalByPath.get(groupKey(group));
      cells.push(
        cell({
          kind: 'rowhead',
          text: group[shut - 1],
          format: block.rowFormats?.[shut - 1],
          colSpan: R - (shut - 1),
          depth: shut - 1,
          rowPath: group,
          isOpen: false,
        }),
        // Without a subtotal of the server nobody knows them.
        ...valueCells(total?.cells ?? [], group, 'subtotal-value'),
      );
      if (hasRowTotals) {
        for (let m = 0; m < M; m++) {
          cells.push(
            cell({
              kind: 'subtotal-value',
              value: total?.total?.[m] ?? null,
              rowPath: group,
              measure: measures[m].key,
            }),
          );
        }
      }
      bodyRows.push({ kind: 'subtotal', cells });
    } else if (!isShut) {
      cells.push(...valueCells(block.cells[i], path, 'value', block.looks?.[i]));

      if (hasRowTotals) {
        for (let m = 0; m < M; m++) {
          cells.push(
            cell({
              kind: 'total-value',
              value: block.rowTotals![i][m] ?? null,
              rowPath: path,
              measure: measures[m].key,
            }),
          );
        }
      }

      bodyRows.push({ kind: 'data', cells });
    }

    // Group boundaries after this row → emit server-provided subtotals,
    // deepest first (the inner group closes before the outer one).
    const next = i + 1 < nRows ? block.rowHeaders[i + 1] : null;
    for (let len = (isShut ? shut : R) - 1; len >= 1; len--) {
      if (next && samePrefix(path, next, len)) continue;
      const st = subtotalByPath.get(groupKey(path.slice(0, len)));
      if (!st) continue;

      // Ancestor header cells (depths above the subtotal's own field) keep
      // spanning through the subtotal's physical row.
      for (let d = 0; d < len - 1; d++) if (open[d]) open[d]!.rowSpan += 1;

      const stCells: PivotModelCell[] = [
        cell({
          kind: 'subtotal-label',
          text: `${formatLabel(st.path[len - 1] ?? '', block.rowFormats?.[len - 1])} — Total`,
          colSpan: R - (len - 1),
          depth: len - 1,
          rowPath: st.path,
        }),
        ...valueCells(st.cells, st.path, 'subtotal-value'),
      ];
      if (hasRowTotals) {
        for (let m = 0; m < M; m++) {
          stCells.push(
            cell({
              kind: 'subtotal-value',
              value: st.total?.[m] ?? null,
              rowPath: st.path,
              measure: measures[m].key,
            }),
          );
        }
      }
      bodyRows.push({ kind: 'subtotal', cells: stCells });
    }
  }

  /* ── footer rows ─────────────────────────────────────────── */
  const footerRows: PivotModelCell[][] = [];
  if (block.colTotals !== undefined || (hasRowTotals && block.grandTotal !== undefined)) {
    const row: PivotModelCell[] = [];
    if (R > 0) row.push(cell({ kind: 'total-label', text: 'Total', colSpan: R, depth: 0 }));
    for (let g = 0; g < G; g++) {
      for (let m = 0; m < M; m++) {
        row.push(
          cell({
            kind: 'total-value',
            value: block.colTotals?.[g * M + m] ?? null,
            colPath: groups[g],
            measure: measures[m].key,
          }),
        );
      }
    }
    if (hasRowTotals) {
      for (let m = 0; m < M; m++) {
        row.push(
          cell({
            kind: 'total-value',
            value: block.grandTotal?.[m] ?? null,
            measure: measures[m].key,
          }),
        );
      }
    }
    footerRows.push(row);
  }

  // Grand totals remain visible when the optional row-total columns are off.
  // A separate labeled row avoids placing an overall result under a specific group.
  if (!hasRowTotals && block.grandTotal !== undefined) {
    for (let m = 0; m < M; m++) {
      footerRows.push([
        ...(colCount > 1
          ? [
              cell({
                kind: 'total-label',
                text: `Total — ${measures[m].label}`,
                colSpan: colCount - 1,
                depth: 0,
              }),
            ]
          : []),
        cell({ kind: 'total-value', value: block.grandTotal[m] ?? null, measure: measures[m].key }),
      ]);
    }
  }

  return { headerRows, bodyRows, footerRows, stickyCols: R, colCount };
}
