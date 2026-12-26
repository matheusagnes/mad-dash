import {
  type ClipboardEvent,
  type CSSProperties,
  Fragment,
  type MouseEvent,
  type ReactNode,
  useCallback,
  useRef,
  useState,
} from 'react';
import { useTranslation } from 'react-i18next';
import { ColumnList } from '../table/ColumnList';
import { ColumnMenu } from '../table/ColumnMenu';
import { asHtml, asText, selectedCells } from '../table/copy';
import { type ColumnType, isPart, type TableReader } from '../table/reading';
import { RecordSheet } from '../table/RecordSheet';
import { SortableHeader } from '../table/SortableHeader';
import { TablePager } from '../table/TablePager';
import { useFrozen } from '../table/use-frozen';
import { moved, shownAs, useTableView, visible, widened } from '../table/view';
import { WidthHandle } from '../table/WidthHandle';
import { BlockHead } from './BlockHead';
import { dataActionLabel, tableRegionLabel } from './accessibility';
import type { BadgeItem, TableBlock, TableColumn } from './types';
import { Icon } from './Icon';
import { Badge } from './Badge';
import { formatNumber, safeLinkHref, safePicture } from './format';
import { Looked } from './Look';
import { lookProps } from './look-props';
import { type Row, tableModel, totalOf, written } from './table-model';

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
  if (kind === 'image') return <Picture key={String(v)} address={v} />;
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

/**
 * The policy of the page only lets the browser read pictures of the sites that the installation
 * allows. Of the others, and of what is no picture, the cell has a link.
 */
function Picture({ address }: { address: Row[string] }) {
  const [isLost, setIsLost] = useState(false);
  const source = safePicture(address);
  if (source === null || isLost)
    return <Cell c={{ key: '', label: '', format: { kind: 'url' } }} v={address} />;
  return (
    <img
      className="tbl-picture"
      src={source}
      alt=""
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      onError={() => setIsLost(true)}
    />
  );
}

function cellCls(c: TableColumn): string {
  return [c.align === 'right' ? 'r' : '', c.mono ? 'mono' : '', c.strong ? 'strong' : '']
    .join(' ')
    .trim();
}

/** Subtotal/total row: label in the 1st column, sums in the `totals` columns. */
function TotalRow({
  label,
  cols,
  totals,
  rows,
  sums,
  known,
  cls,
  place,
}: {
  label: string;
  cols: TableColumn[];
  totals: string[];
  rows: Row[];
  /** Of rows that are not here. */
  sums?: Record<string, number>;
  known?: Record<string, number>;
  cls: string;
  /** The class and the place of each column, from the one with the numbers of the rows. */
  place: Place;
}) {
  return (
    <tr className={cls}>
      {place.first === 1 && <td {...place.of(-1, 'tbl-n')} />}
      {cols.map((c, ci) => {
        const value = totals.includes(c.key) ? totalOf(c, rows, sums, known) : undefined;
        const text = value === undefined ? '' : formatNumber(value, c.format);
        return (
          <td
            key={ci}
            {...place.of(ci, cellCls(c))}
            data-value={ci === 0 ? undefined : value}
            data-name={place.isList && ci > 0 && text ? c.label : undefined}
          >
            {ci === 0 ? `${label}${text && `: ${text}`}` : text}
          </td>
        );
      })}
    </tr>
  );
}

interface Place {
  /** 1 when the first column has the numbers of the rows. */
  first: 0 | 1;
  isList: boolean;
  of: (
    column: number,
    cls: string,
    style?: CSSProperties,
  ) => { className: string; style?: CSSProperties };
}

export function DataTable({
  block,
  onRowClick,
  actions = [],
  reader,
  headerOf,
}: {
  block: TableBlock;
  /** What goes next to the name of a column, when there is no reader. */
  headerOf?: (column: TableColumn) => ReactNode;
  /** Without it the table is only what `rows` has. */
  reader?: TableReader;
  /** Fired with the ORIGINAL row index (aligned with block.rows / block.k) — feeds drill-down. */
  onRowClick?: (rowIndex: number, column: string) => void;
  /** Columns that do something else, which need a button of their own. */
  actions?: string[];
}) {
  const meta = reader?.meta;
  const partial = isPart(meta);
  const { t } = useTranslation('table');
  const model = tableModel(block, partial);
  const { totals, groups, showGrand } = model;
  const [view, setView] = useTableView(reader?.widget);
  // What a click opened has columns of its own, which nobody arranged.
  const isOwn = reader?.widget !== undefined && !reader.reading.path;
  const cols = isOwn ? visible(model.cols, view) : model.cols;
  const grouped = groups !== null;
  const { freeze = 1, stripes, numbers, wrap, widths } = block.grid ?? {};
  const isList = (isOwn ? view.list : undefined) ?? block.grid?.list ?? false;
  const widthOf = (key: string) => (isOwn ? view.widths?.[key] : undefined) ?? widths?.[key];

  const region = useRef<HTMLDivElement>(null);
  const tableRef = useRef<HTMLTableElement>(null);
  const menuButton = useRef<HTMLButtonElement | null>(null);
  const listButton = useRef<HTMLButtonElement>(null);
  const [listing, setListing] = useState(false);
  const [record, setRecord] = useState<number | null>(null);
  const closeRecord = useCallback(() => setRecord(null), []);
  const lefts = useFrozen(
    region,
    tableRef,
    isList ? 0 : freeze + (numbers ? 1 : 0),
    cols.map((c) => `${c.key}:${widthOf(c.key) ?? ''}`).join(),
  );
  const place: Place = {
    first: numbers ? 1 : 0,
    isList,
    of: (column, cls, style) => {
      const left = lefts[column + (numbers ? 1 : 0)];
      const width = column < 0 || isList ? undefined : widthOf(cols[column].key);
      return {
        className: [cls, left === undefined ? '' : 'tbl-frozen', width ? 'tbl-cut' : '']
          .filter(Boolean)
          .join(' '),
        style: {
          ...style,
          ...(left === undefined ? {} : { left }),
          ...(width ? { width, minWidth: width, maxWidth: width } : {}),
        },
      };
    },
  };
  const before = meta ? (meta.page - 1) * meta.size : 0;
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

  const looks = new Map(block.looks?.map((l) => [l.col, l.cells]));
  const bodyRow = (row: Row, key: string | number, index: number) => (
    <tr
      key={key}
      className={
        [onRowClick ? 'tbl-click' : '', stripes && index % 2 ? 'tbl-odd' : ''].join(' ').trim() ||
        undefined
      }
    >
      {numbers && <td {...place.of(-1, 'tbl-n')}>{formatNumber(before + index + 1)}</td>}
      {cols.map((c, ci) => {
        const v = row[c.key];
        const isLink = c.format?.kind === 'url' || c.format?.kind === 'email';
        const look = looks.get(c.key)?.[index];
        const { cls, style } = lookProps(look);
        const action =
          (ci === 0 || actions.includes(c.key)) && onRowClick ? (
            <button
              type="button"
              className="data-action"
              aria-label={dataActionLabel(
                [grouped ? String(row[block.groupBy!] ?? '') : '', c.label, written(v, c)],
                index + 1,
              )}
              onClick={(event) => {
                event.stopPropagation();
                onRowClick(index, c.key);
              }}
            >
              {isLink ? <Icon name="search" size={14} /> : <Cell c={c} v={v} />}
            </button>
          ) : null;
        return (
          <td
            key={ci}
            {...place.of(ci, cellCls(c) + cls, style)}
            data-value={typeof v === 'number' ? v : undefined}
            data-name={place.isList && ci > 0 ? c.label : undefined}
            onClick={onRowClick ? () => onRowClick(index, c.key) : undefined}
            data-label={c.format?.kind === 'date' ? String(v ?? '') : undefined}
          >
            <Looked look={look}>
              {action && !isLink ? (
                action
              ) : (
                <>
                  <Cell c={c} v={v} />
                  {action}
                </>
              )}
            </Looked>
            {ci === 0 && reader && (
              <button
                type="button"
                className="tbl-open"
                aria-label={t('openRecord', { at: formatNumber(before + index + 1) })}
                onClick={(event) => { event.stopPropagation(); setRecord(index); }}
              >
                <Icon name="search" size={12} />
              </button>
            )}
          </td>
        );
      })}
    </tr>
  );

  return (
    <div className="block">
      <BlockHead title={block.title} />
      <div
        ref={region}
        className={reader?.busy ? 'tbl-scroll tbl-busy' : 'tbl-scroll'}
        tabIndex={0}
        role="region"
        aria-label={tableRegionLabel('table', block.title)}
        onCopy={copy}
      >
        <table
          ref={tableRef}
          className={['tbl', wrap && 'tbl-wrap', isList && 'tbl-list'].filter(Boolean).join(' ')}
        >
          <thead>
            <tr>
              {numbers && (
                <th {...place.of(-1, 'tbl-n')}>
                  <span aria-hidden="true">#</span>
                </th>
              )}
              {cols.map((c, i) => {
                const { className, style } = place.of(i, c.align === 'right' ? 'r' : '');
                const handle = isOwn && (
                  <WidthHandle
                    label={c.label || c.key}
                    width={widthOf(c.key)}
                    onWidth={(width) => setView(widened(view, c.key, width))}
                  />
                );
                return reader && typeOf(c.key) !== '' ? (
                  <SortableHeader
                    key={i}
                    className={className}
                    style={style}
                    column={c}
                    reading={reader.reading}
                    onRead={reader.onRead}
                    menuOpen={menuOf === c.key}
                    onMenu={(button) => {
                      menuButton.current = button;
                      setMenuOf(menuOf === c.key ? null : c.key);
                    }}
                  >
                    {handle}
                  </SortableHeader>
                ) : (
                  <th key={i} className={className} style={style} data-label={c.label}>
                    {c.label}
                    {headerOf?.(c)}
                    {handle}
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {!grouped && block.rows.map((row, ri) => bodyRow(row, ri, ri))}
            {groups?.map((g, gi) => (
              <Fragment key={gi}>
                <tr className="tbl-group">
                  <td colSpan={cols.length + place.first}>
                    {g.name} <span className="tbl-group-n">({g.rows.length})</span>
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
                    place={place}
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
                place={place}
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
          onMove={{
            before:
              isOwn && cols[0] !== menuColumn
                ? () => setView(moved(model.cols, view, menuColumn.key, -1))
                : undefined,
            after:
              isOwn && cols.at(-1) !== menuColumn
                ? () => setView(moved(model.cols, view, menuColumn.key, 1))
                : undefined,
            hide:
              isOwn && cols.length > 1
                ? () => setView(shownAs(view, menuColumn.key, false))
                : undefined,
          }}
          trigger={menuButton}
          onClose={() => setMenuOf(null)}
        />
      )}
      {reader && meta && (
        <TablePager meta={meta} shown={block.rows.length} reader={reader} onCopy={copyAll}>
          {isOwn && (
            <button
              type="button"
              className="tbl-foot-btn"
              aria-label={t('asList')}
              title={t('asList')}
              aria-pressed={isList}
              onClick={() => setView({ ...view, list: !isList })}
            >
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M4 5h16v5H4zM4 14h16v5H4z" />
              </svg>
            </button>
          )}
          {isOwn && model.cols.length > 1 && (
            <button
              ref={listButton}
              type="button"
              className="tbl-foot-btn"
              aria-label={t('columns')}
              title={t('columns')}
              aria-haspopup="dialog"
              aria-expanded={listing}
              onClick={() => setListing(!listing)}
            >
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M4 5h16v14H4zM9.5 5v14M14.5 5v14" />
              </svg>
            </button>
          )}
        </TablePager>
      )}
      {listing && (
        <ColumnList
          columns={model.cols}
          view={view}
          onView={setView}
          trigger={listButton}
          onClose={() => setListing(false)}
        />
      )}
      {record !== null && (
        <RecordSheet
          columns={block.columns}
          rows={block.rows}
          at={record}
          reader={reader}
          draw={(column, row) => <Cell c={column} v={row[column.key]} />}
          onClose={closeRecord}
        />
      )}
      {block.note && (
        <div className="block-note">
          <Icon name="shield" size={12} /> {block.note}
        </div>
      )}
    </div>
  );
}
