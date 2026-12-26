import { type ClipboardEvent, Fragment, type MouseEvent, useRef, useState } from 'react';
import { ColumnMenu } from '../table/ColumnMenu';
import { asHtml, asText, selectedCells } from '../table/copy';
import { type ColumnType, isPart, type TableReader } from '../table/reading';
import { SortableHeader } from '../table/SortableHeader';
import { TablePager } from '../table/TablePager';
import { dataActionLabel, tableRegionLabel } from './accessibility';
import type { BadgeItem, TableBlock, TableColumn } from './types';
import { Icon } from './Icon';
import { Badge } from './Badge';
import { formatLabel, formatNumber, safeLinkHref } from './format';
import { Looked } from './Look';
import { lookProps } from './look-props';

type Row = Record<string, string | number | BadgeItem>;

/**
 * One cell's content. Order matters: badges are their own value shape, link
 * intents win over plain text, and everything numeric formats through the
 * column's descriptor so a BRL column reads as money in body AND totals.
 *
 * A link inside a drillable row must stop the click from bubbling — otherwise
 * following it would also fire the row's drill-down.
 */
function Cell({ c, v }: { c: TableColumn; v: Row[string] }) {
  if (c.type === 'badge') return <Badge b={v as BadgeItem} />;

  const kind = c.format?.kind;
  if (kind === 'url' || kind === 'email') {
    const href = safeLinkHref(v, kind);
    // An unsafe or malformed value degrades to plain text — never a link.
    if (href === null) return <>{v as string}</>;
    return (
      <a
        className="tbl-link"
        href={href}
        target={kind === 'url' ? '_blank' : undefined}
        rel="noreferrer noopener"
        onClick={(e: MouseEvent) => e.stopPropagation()}
      >
        {v as string}
      </a>
    );
  }

  return <>{written(v, c)}</>;
}

function written(v: Row[string], c: TableColumn): string {
  if (typeof v === 'object' && v !== null) return v.label;
  if (typeof v === 'number' && c.format?.kind !== 'date') return formatNumber(v, c.format);
  return formatLabel(String(v ?? ''), c.format);
}

function cellCls(c: TableColumn): string {
  return [c.align === 'right' ? 'r' : '', c.mono ? 'mono' : '', c.strong ? 'strong' : '']
    .join(' ')
    .trim();
}

/**
 * Subtotal/total row: label in the 1st column, sums in the `totals` columns.
 * An average or a ratio has no sum: its total is the one `known` by the server.
 */
function TotalRow({
  label,
  cols,
  totals,
  rows,
  sums,
  known,
  cls,
}: {
  label: string;
  cols: TableColumn[];
  totals: string[];
  rows: Row[];
  /** Of rows that are not here. */
  sums?: Record<string, number>;
  known?: Record<string, number>;
  cls: string;
}) {
  const total = ({ key, format }: TableColumn) => {
    if (format?.noSum) return known?.[key];
    return (
      sums?.[key] ??
      rows.reduce((acc, r) => acc + (typeof r[key] === 'number' ? (r[key] as number) : 0), 0)
    );
  };
  return (
    <tr className={cls}>
      {cols.map((c, ci) => {
        const value = ci > 0 && totals.includes(c.key) ? total(c) : undefined;
        return (
          <td key={ci} className={cellCls(c)} data-value={value}>
            {ci === 0 ? label : value === undefined ? '' : formatNumber(value, c.format)}
          </td>
        );
      })}
    </tr>
  );
}

export function DataTable({
  block,
  onRowClick,
  reader,
}: {
  block: TableBlock;
  /** Without it the table is only what `rows` has. */
  reader?: TableReader;
  /** Fired with the ORIGINAL row index (aligned with block.rows / block.k) — feeds drill-down. */
  onRowClick?: (rowIndex: number) => void;
}) {
  const grouped = block.groupBy !== undefined;
  // The grouping column becomes the band — it disappears from the body.
  const cols = grouped ? block.columns.filter((c) => c.key !== block.groupBy) : block.columns;
  const totals = (block.totals ?? []).filter((k) => cols.some((c) => c.key === k));
  const meta = reader?.meta;
  const partial = isPart(meta);
  // The sum of a page would look like the one of the table.
  const showGrand = totals.length > 0 && block.grandTotal !== false && (!partial || !!block.sums);

  const region = useRef<HTMLDivElement>(null);
  const tableRef = useRef<HTMLTableElement>(null);
  const menuButton = useRef<HTMLButtonElement | null>(null);
  const [menuOf, setMenuOf] = useState<string | null>(null);
  const typeOf = (key: string): ColumnType =>
    meta?.columns.find((column) => column.key === key)?.type ?? '';
  const menuColumn = cols.find((c) => c.key === menuOf);
  const menuType = menuOf === null ? '' : typeOf(menuOf);

  const copy = (event: ClipboardEvent) => {
    const cells = tableRef.current && selectedCells(tableRef.current);
    if (!cells) return;
    event.preventDefault();
    event.clipboardData.setData('text/plain', asText(cells));
    event.clipboardData.setData('text/html', asHtml(cells));
  };
  // The command raises the event above. The other API needs a permission that a page in an
  // iframe seldom has.
  const copyAll = () => {
    window.getSelection()?.removeAllRanges();
    region.current?.focus({ preventScroll: true });
    return document.execCommand('copy');
  };

  // Groups in order of first appearance of the value. `indices` keeps the
  // ORIGINAL row positions so onRowClick stays aligned with block.rows/k.
  const groups: Array<{ label: string; rows: Row[]; indices: number[] }> = [];
  if (grouped) {
    const byLabel = new Map<string, { label: string; rows: Row[]; indices: number[] }>();
    block.rows.forEach((row, index) => {
      const v = row[block.groupBy!];
      const label = typeof v === 'object' && v !== null ? (v as BadgeItem).label : String(v ?? '—');
      let g = byLabel.get(label);
      if (!g) {
        g = { label, rows: [], indices: [] };
        byLabel.set(label, g);
        groups.push(g);
      }
      g.rows.push(row);
      g.indices.push(index);
    });
  }

  const looks = new Map(block.looks?.map((l) => [l.col, l.cells]));
  const bodyRow = (row: Row, key: string | number, index: number) => (
    <tr
      key={key}
      className={onRowClick ? 'tbl-click' : undefined}
      onClick={onRowClick ? () => onRowClick(index) : undefined}
    >
      {cols.map((c, ci) => {
        const v = row[c.key];
        const isLink = c.format?.kind === 'url' || c.format?.kind === 'email';
        const look = looks.get(c.key)?.[index];
        const { cls, style } = lookProps(look);
        const action = ci === 0 && onRowClick ? (
          <button
            type="button"
            className="data-action"
            aria-label={dataActionLabel([grouped ? String(row[block.groupBy!] ?? '') : '', c.label, written(v, c)], index + 1)}
            onClick={(event) => { event.stopPropagation(); onRowClick(index); }}
          >
            {isLink ? <Icon name="search" size={14} /> : <Cell c={c} v={v} />}
          </button>
        ) : null;
        return (
          <td
            key={ci}
            className={cellCls(c) + cls}
            style={style}
            data-value={typeof v === 'number' ? v : undefined}
          >
            <Looked look={look}>
              {action && !isLink ? action : <><Cell c={c} v={v} />{action}</>}
            </Looked>
          </td>
        );
      })}
    </tr>
  );

  return (
    <div className="block">
      <div className="block-head">
        <span className="block-title">{block.title}</span>
      </div>
      <div
        ref={region}
        className={reader?.busy ? 'tbl-scroll tbl-busy' : 'tbl-scroll'}
        tabIndex={0}
        role="region"
        aria-label={tableRegionLabel('table', block.title)}
        onCopy={copy}
      >
        <table ref={tableRef} className="tbl">
          <thead>
            <tr>
              {cols.map((c, i) =>
                reader && typeOf(c.key) !== '' ? (
                  <SortableHeader
                    key={i}
                    column={c}
                    reading={reader.reading}
                    onRead={reader.onRead}
                    menuOpen={menuOf === c.key}
                    onMenu={(button) => {
                      menuButton.current = button;
                      setMenuOf(menuOf === c.key ? null : c.key);
                    }}
                  />
                ) : (
                  <th key={i} className={c.align === 'right' ? 'r' : ''}>
                    {c.label}
                  </th>
                ),
              )}
            </tr>
          </thead>
          <tbody>
            {!grouped && block.rows.map((row, ri) => bodyRow(row, ri, ri))}
            {grouped &&
              groups.map((g, gi) => (
                <Fragment key={gi}>
                  <tr className="tbl-group">
                    <td colSpan={cols.length}>
                      {g.label} <span className="tbl-group-n">({g.rows.length})</span>
                    </td>
                  </tr>
                  {g.rows.map((row, ri) => bodyRow(row, `${gi}-${ri}`, g.indices[ri]))}
                  {totals.length > 0 && g.rows.length > 1 && !partial && (
                    <TotalRow
                      label="Subtotal"
                      cols={cols}
                      totals={totals}
                      rows={g.rows}
                      known={block.subtotalRows?.find((row) => row.group === g.label)?.values}
                      cls="tbl-subtotal"
                    />
                  )}
                </Fragment>
              ))}
            {showGrand && (
              <TotalRow
                label="Total"
                cols={cols}
                totals={totals}
                rows={block.rows}
                sums={partial ? block.sums : undefined}
                known={block.totalRow}
                cls="tbl-grand"
              />
            )}
          </tbody>
        </table>
      </div>
      {reader && menuColumn && menuType !== '' && (
        <ColumnMenu
          key={menuColumn.key}
          column={menuColumn}
          type={menuType}
          reader={reader}
          trigger={menuButton}
          onClose={() => setMenuOf(null)}
        />
      )}
      {reader && meta && (
        <TablePager meta={meta} shown={block.rows.length} reader={reader} onCopy={copyAll} />
      )}
      {block.note && (
        <div className="block-note">
          <Icon name="shield" size={12} /> {block.note}
        </div>
      )}
    </div>
  );
}
