// Hand-rolled pivot renderer (decision: no TanStack Table — aggregation
// already came from the server and a 1-D column model cannot express column
// subtotals). Renders the pure model from pivot-model.ts with sticky two-axis
// headers: thead sticks to the top, the first N row-header columns stick to
// the left, with a z-index ladder where they cross (.pvt* classes, styled by
// embed.css / blocks-studio.css).
//
// Sticky-left offsets: CSS alone cannot know each column's width, so the
// row-header columns get a fixed width token (--pvt-rh-w) and each sticky
// cell computes its own `left` from its depth.

import { useMemo, type CSSProperties } from 'react';
import { dataActionLabel, tableRegionLabel } from './accessibility';
import type { PivotBlock } from './types';
import { buildPivotModel, measureFormats, type PivotModelCell } from './pivot-model';

import { formatLabel, formatNumber } from './format';
import { Looked } from './Look';
import { lookProps } from './look-props';

export interface PivotCellClickInfo {
  /** Row-axis path of the clicked cell (full for data cells, prefix for subtotals). */
  rowPath: string[];
  /** Column-axis path of the clicked cell ([] on the degenerate 0-col pivot). */
  colPath: string[];
  /** Measure key of the clicked cell. */
  measure: string;
  value: number | null;
}

interface Props {
  block: PivotBlock;
  /** Fired when a value/subtotal cell is clicked — feeds drill-down. */
  onCellClick?: (info: PivotCellClickInfo) => void;
}

const STICKY_KINDS = new Set(['corner', 'rowhead', 'subtotal-label', 'total-label']);

function stickyStyle(c: PivotModelCell): CSSProperties | undefined {
  if (c.depth === undefined || !STICKY_KINDS.has(c.kind)) return undefined;
  // Each row-header column is --pvt-rh-w wide; offset = depth × width.
  return { left: `calc(${c.depth} * var(--pvt-rh-w, 140px))` };
}

function cellClass(c: PivotModelCell): string {
  const cls: string[] = [];
  switch (c.kind) {
    case 'corner': cls.push('pvt-h', 'pvt-corner'); break;
    case 'colgroup': cls.push('pvt-h', 'pvt-cg'); break;
    case 'measure': cls.push('pvt-h', 'pvt-m'); break;
    case 'totalhead': cls.push('pvt-h', 'pvt-th-total'); break;
    case 'rowhead': cls.push('pvt-rh'); break;
    case 'value': cls.push('pvt-v', 'r'); break;
    case 'subtotal-label': cls.push('pvt-rh', 'pvt-sub-lbl'); break;
    case 'subtotal-value': cls.push('pvt-v', 'pvt-sub-v', 'r'); break;
    case 'total-label': cls.push('pvt-rh', 'pvt-total-lbl'); break;
    case 'total-value': cls.push('pvt-v', 'pvt-total-v', 'r'); break;
  }
  return cls.join(' ');
}

export function PivotTable({ block, onCellClick }: Props) {
  const model = useMemo(() => buildPivotModel(block), [block]);
  const formats = useMemo(() => measureFormats(block), [block]);

  const clickable = (c: PivotModelCell): boolean =>
    onCellClick !== undefined &&
    (c.kind === 'value' || c.kind === 'subtotal-value') &&
    c.measure !== undefined &&
    c.rowPath !== undefined;

  const handleClick = (c: PivotModelCell) => {
    if (!clickable(c)) return;
    onCellClick!({
      rowPath: c.rowPath ?? [],
      colPath: c.colPath ?? [],
      measure: c.measure!,
      value: c.value ?? null,
    });
  };

  const renderCell = (c: PivotModelCell, key: number, header: boolean) => {
    const Tag = header || c.kind === 'corner' ? 'th' : 'td';
    const isValue = c.text === undefined;
    // Cells (and totals) format with THEIR measure's descriptor, so a BRL
    // measure beside a percent one each read correctly in the same matrix.
    const content = isValue
      ? c.value == null
        ? ''
        : formatNumber(c.value, formats.get(c.measure ?? ''))
      : formatLabel(c.text ?? '', c.format);
    const canClick = clickable(c);
    const { cls, style } = lookProps(c.look);
    return (
      <Tag
        key={key}
        className={cellClass(c) + (canClick ? ' pvt-click' : '') + cls}
        colSpan={c.colSpan > 1 ? c.colSpan : undefined}
        rowSpan={c.rowSpan > 1 ? c.rowSpan : undefined}
        style={style ?? stickyStyle(c)}
        scope={c.kind === 'corner' || c.kind === 'colgroup' ? 'col' : undefined}
        onClick={canClick ? () => handleClick(c) : undefined}
      >
        {canClick ? (
          <button
            type="button"
            className="data-action"
            aria-label={dataActionLabel([...(c.rowPath ?? []), ...(c.colPath ?? []), block.measures.find((m) => m.key === c.measure)?.label, String(content ?? '')])}
            onClick={(event) => { event.stopPropagation(); handleClick(c); }}
          >
            <Looked look={c.look}>{content || '—'}</Looked>
          </button>
        ) : <Looked look={c.look}>{content}</Looked>}
      </Tag>
    );
  };

  return (
    <div className="block block-pivot">
      {block.title && (
        <div className="block-head"><span className="block-title">{block.title}</span></div>
      )}
      <div
        className="pvt-scroll"
        tabIndex={0}
        role="region"
        aria-label={tableRegionLabel('pivot', block.title)}
      >
        <table className="pvt">
          <thead>
            {model.headerRows.map((row, ri) => (
              <tr key={ri} className="pvt-hrow">
                {row.map((c, ci) => renderCell(c, ci, true))}
              </tr>
            ))}
          </thead>
          <tbody>
            {model.bodyRows.map((row, ri) => (
              <tr key={ri} className={row.kind === 'subtotal' ? 'pvt-row pvt-sub' : 'pvt-row'}>
                {row.cells.map((c, ci) => renderCell(c, ci, false))}
              </tr>
            ))}
          </tbody>
          {model.footerRows.length > 0 && (
            <tfoot>
              {model.footerRows.map((row, ri) => (
                <tr key={ri} className="pvt-row pvt-total">
                  {row.map((c, ci) => renderCell(c, ci, false))}
                </tr>
              ))}
            </tfoot>
          )}
        </table>
      </div>
    </div>
  );
}
