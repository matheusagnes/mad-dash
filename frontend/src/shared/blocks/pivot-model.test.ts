import { describe, expect, it } from 'vitest';
import type { PivotBlock } from './types';
import { buildPivotModel } from './pivot-model';

function block(over: Partial<PivotBlock>): PivotBlock {
  return {
    type: 'pivot',
    rowFields: [],
    colFields: [],
    rowHeaders: [],
    colHeaders: [[]],
    measures: [{ key: 'rev', label: 'Revenue' }],
    cells: [],
    ...over,
  };
}

describe('buildPivotModel — 1 row field × 1 col field', () => {
  const model = buildPivotModel(block({
    rowFields: ['Region'],
    colFields: ['Year'],
    rowHeaders: [['South'], ['North']],
    colHeaders: [['2024'], ['2025']],
    cells: [[10, 20], [30, null]],
    rowTotals: [[30], [30]],
    colTotals: [40, 20],
    grandTotal: [60],
  }));

  it('emits a single header row (no measures row for single-measure)', () => {
    expect(model.headerRows).toHaveLength(1);
    const [corner, y24, y25, total] = model.headerRows[0];
    expect(corner).toMatchObject({ kind: 'corner', text: 'Region', rowSpan: 1, depth: 0 });
    // Single-measure leaf: the leaf column header IS the value-column header.
    expect(y24).toMatchObject({ kind: 'colgroup', text: '2024', colSpan: 1, colPath: ['2024'], measure: 'rev' });
    expect(y25).toMatchObject({ kind: 'colgroup', text: '2025', colPath: ['2025'] });
    expect(total).toMatchObject({ kind: 'totalhead', text: 'Total', measure: 'rev' });
  });

  it('emits data rows with full click paths and a row-total column', () => {
    expect(model.bodyRows).toHaveLength(2);
    const r0 = model.bodyRows[0];
    expect(r0.kind).toBe('data');
    expect(r0.cells).toHaveLength(4); // rowhead + 2 values + row total
    expect(r0.cells[0]).toMatchObject({ kind: 'rowhead', text: 'South', depth: 0 });
    expect(r0.cells[1]).toMatchObject({
      kind: 'value', value: 10, rowPath: ['South'], colPath: ['2024'], measure: 'rev',
    });
    expect(r0.cells[3]).toMatchObject({ kind: 'total-value', value: 30, measure: 'rev' });
  });

  it('preserves empty cells as null (never 0)', () => {
    expect(model.bodyRows[1].cells[2]).toMatchObject({ kind: 'value', value: null, colPath: ['2025'] });
  });

  it('emits the totals footer with the grand total last', () => {
    expect(model.footerRows).toHaveLength(1);
    const footer = model.footerRows[0];
    expect(footer[0]).toMatchObject({ kind: 'total-label', text: 'Total', colSpan: 1, depth: 0 });
    expect(footer[1]).toMatchObject({ kind: 'total-value', value: 40, colPath: ['2024'] });
    expect(footer[3]).toMatchObject({ kind: 'total-value', value: 60, measure: 'rev' });
  });

  it('reports sticky/column geometry', () => {
    expect(model.stickyCols).toBe(1);
    expect(model.colCount).toBe(4); // 1 rowhead + 2 values + 1 total
  });
});

describe('buildPivotModel — 2 nested row fields (rowSpan merge)', () => {
  const model = buildPivotModel(block({
    rowFields: ['Region', 'City'],
    rowHeaders: [['South', 'SP'], ['South', 'RJ'], ['North', 'MAN']],
    cells: [[10], [20], [30]],
  }));

  it('merges repeated outer row headers via rowSpan', () => {
    expect(model.bodyRows[0].cells[0]).toMatchObject({ kind: 'rowhead', text: 'South', rowSpan: 2 });
    // The spanned row does not re-emit the outer header cell.
    expect(model.bodyRows[1].cells).toHaveLength(2); // rowhead 'RJ' + value
    expect(model.bodyRows[1].cells[0]).toMatchObject({ kind: 'rowhead', text: 'RJ', depth: 1 });
    expect(model.bodyRows[2].cells[0]).toMatchObject({ kind: 'rowhead', text: 'North', rowSpan: 1 });
  });

  it('labels the value column with the measure on a 0-col pivot', () => {
    expect(model.headerRows).toHaveLength(1);
    const last = model.headerRows[0].at(-1);
    expect(last).toMatchObject({ kind: 'measure', text: 'Revenue', measure: 'rev', colPath: [] });
  });
});

describe('buildPivotModel — 3 nested row fields + subtotals at every depth', () => {
  const model = buildPivotModel(block({
    rowFields: ['A', 'B', 'C'],
    rowHeaders: [['a1', 'b1', 'c1'], ['a1', 'b1', 'c2'], ['a1', 'b2', 'c3'], ['a2', 'b3', 'c4']],
    cells: [[1], [2], [3], [4]],
    rowSubtotals: [
      { path: ['a1', 'b1'], cells: [3] },
      { path: ['a1', 'b2'], cells: [3] },
      { path: ['a1'], cells: [6] },
      { path: ['a2', 'b3'], cells: [4] },
      { path: ['a2'], cells: [4] },
    ],
  }));

  it('interleaves subtotal rows deepest-first at each group boundary', () => {
    expect(model.bodyRows.map((r) => r.kind)).toEqual([
      'data', 'data', 'subtotal',            // a1/b1 rows then "b1 — Total"
      'data', 'subtotal', 'subtotal',        // a1/b2 row, "b2 — Total", "a1 — Total"
      'data', 'subtotal', 'subtotal',        // a2/b3 row, "b3 — Total", "a2 — Total"
    ]);
  });

  it('places subtotal labels at the subtotal depth (Excel style)', () => {
    const b1 = model.bodyRows[2].cells[0];
    expect(b1).toMatchObject({
      kind: 'subtotal-label', text: 'b1 — Total', colSpan: 2, depth: 1, rowPath: ['a1', 'b1'],
    });
    const a1 = model.bodyRows[5].cells[0];
    expect(a1).toMatchObject({ kind: 'subtotal-label', text: 'a1 — Total', colSpan: 3, depth: 0 });
    // Subtotal value carries the PARTIAL row path (drill by prefix).
    expect(model.bodyRows[5].cells[1]).toMatchObject({ kind: 'subtotal-value', value: 6, rowPath: ['a1'] });
  });

  it('extends ancestor rowSpans through inner subtotal rows only', () => {
    // 'a1' spans its 3 data rows + the two INNER subtotal rows (b1, b2) — not
    // its own "a1 — Total" row.
    expect(model.bodyRows[0].cells[0]).toMatchObject({ text: 'a1', rowSpan: 5 });
    // 'b1' spans its 2 data rows only — never its own subtotal row.
    expect(model.bodyRows[0].cells[1]).toMatchObject({ text: 'b1', rowSpan: 2 });
    // 'a2' spans 1 data row + inner b3 subtotal.
    expect(model.bodyRows[6].cells[0]).toMatchObject({ text: 'a2', rowSpan: 2 });
  });
});

describe('buildPivotModel — 2 col fields', () => {
  const model = buildPivotModel(block({
    rowFields: ['Region'],
    colFields: ['Quarter', 'Month'],
    rowHeaders: [['South']],
    colHeaders: [['Q1', 'Jan'], ['Q1', 'Feb'], ['Q2', 'Apr']],
    cells: [[1, 2, 3]],
  }));

  it('groups adjacent equal prefixes with colSpan on the outer header row', () => {
    expect(model.headerRows).toHaveLength(2);
    const [corner, q1, q2] = model.headerRows[0];
    expect(corner).toMatchObject({ kind: 'corner', rowSpan: 2 });
    expect(q1).toMatchObject({ kind: 'colgroup', text: 'Q1', colSpan: 2, colPath: ['Q1'] });
    expect(q2).toMatchObject({ kind: 'colgroup', text: 'Q2', colSpan: 1 });
  });

  it('gives leaf header cells the full column path and the measure', () => {
    const leafs = model.headerRows[1];
    expect(leafs.map((c) => c.text)).toEqual(['Jan', 'Feb', 'Apr']);
    expect(leafs[1]).toMatchObject({ colPath: ['Q1', 'Feb'], measure: 'rev' });
  });
});

describe('buildPivotModel — multi-measure', () => {
  const model = buildPivotModel(block({
    rowFields: ['Region'],
    colFields: ['Year'],
    rowHeaders: [['South']],
    colHeaders: [['2024'], ['2025']],
    measures: [{ key: 'rev', label: 'Revenue' }, { key: 'qty', label: 'Qty' }],
    cells: [[1, 2, 3, 4]],
    rowTotals: [[4, 6]],
    colTotals: [1, 2, 3, 4],
    grandTotal: [4, 6],
  }));

  it('adds a measures header row under the column groups', () => {
    expect(model.headerRows).toHaveLength(2);
    const [corner, y24, y25, total] = model.headerRows[0];
    expect(corner).toMatchObject({ kind: 'corner', rowSpan: 2 });
    expect(y24).toMatchObject({ kind: 'colgroup', text: '2024', colSpan: 2 });
    expect(y25).toMatchObject({ colSpan: 2 });
    expect(total).toMatchObject({ kind: 'totalhead', text: 'Total', colSpan: 2, rowSpan: 1 });
    const measuresRow = model.headerRows[1];
    // 2 groups × 2 measures + 2 total measure labels
    expect(measuresRow.map((c) => c.text)).toEqual(['Revenue', 'Qty', 'Revenue', 'Qty', 'Revenue', 'Qty']);
    expect(measuresRow[1]).toMatchObject({ kind: 'measure', measure: 'qty', colPath: ['2024'] });
  });

  it('lays out the body as group × measure with per-measure totals', () => {
    const cells = model.bodyRows[0].cells;
    expect(cells).toHaveLength(7); // rowhead + 4 values + 2 row totals
    expect(cells[2]).toMatchObject({ kind: 'value', value: 2, colPath: ['2024'], measure: 'qty' });
    expect(cells[3]).toMatchObject({ kind: 'value', value: 3, colPath: ['2025'], measure: 'rev' });
    expect(cells[6]).toMatchObject({ kind: 'total-value', value: 6, measure: 'qty' });
    expect(model.colCount).toBe(7);
  });

  it('ends the footer with one grand total per measure', () => {
    const footer = model.footerRows[0];
    expect(footer.at(-2)).toMatchObject({ kind: 'total-value', value: 4, measure: 'rev' });
    expect(footer.at(-1)).toMatchObject({ kind: 'total-value', value: 6, measure: 'qty' });
  });
});

describe('buildPivotModel — degenerate 0-col pivot', () => {
  it('renders a single implicit column group even when colHeaders is empty', () => {
    const model = buildPivotModel(block({
      rowFields: ['Region'],
      colFields: [],
      rowHeaders: [['South']],
      colHeaders: [], // un-normalized emitter output — model guards too
      cells: [[42]],
    }));
    expect(model.headerRows).toHaveLength(1);
    expect(model.headerRows[0]).toHaveLength(2); // corner + measure label
    expect(model.headerRows[0][1]).toMatchObject({ kind: 'measure', text: 'Revenue', colPath: [] });
    expect(model.bodyRows[0].cells[1]).toMatchObject({ kind: 'value', value: 42, colPath: [], rowPath: ['South'] });
    expect(model.colCount).toBe(2);
    expect(model.footerRows).toHaveLength(0); // no totals provided → no footer
  });
});
