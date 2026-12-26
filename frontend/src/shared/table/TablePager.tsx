import { type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { formatNumber } from '../blocks/format';
import { filtered, type TableMeta, type TableReader, turned } from './reading';

/** Under the table: which rows these are, the other ones, and the whole page to copy. */
export function TablePager({
  meta,
  shown,
  reader,
  onCopy,
  children,
}: {
  meta: TableMeta;
  shown: number;
  reader: TableReader;
  onCopy: () => boolean;
  /** More to do with the table. */
  children?: ReactNode;
}) {
  const { t } = useTranslation('table');
  const { reading, busy, onRead } = reader;
  const [copied, setCopied] = useState(false);
  const conditions = reading.where ?? [];
  const first = (meta.page - 1) * meta.size;

  useEffect(() => {
    if (!copied) return;
    const later = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(later);
  }, [copied]);

  const range = { from: formatNumber(first + 1), to: formatNumber(first + shown) };
  const isPaged = meta.page > 1 || meta.more;

  return (
    <nav className="tbl-foot" aria-label={t('pages')} aria-busy={busy}>
      <span className="tbl-range" role="status">
        {shown === 0
          ? t('noRows')
          : meta.rows === null
            ? t('range', range)
            : t('rangeOf', { ...range, total: formatNumber(meta.rows) })}
      </span>
      {conditions.length > 0 && (
        <button
          type="button"
          className="tbl-foot-btn"
          onClick={() =>
            onRead(conditions.reduce((left, one) => filtered(left, one.column, undefined), reading))
          }
        >
          {t('clearFilters')}
        </button>
      )}
      <span className="tbl-foot-end">
        {children}
        {shown > 0 && (
          <button
            type="button"
            className="tbl-foot-btn"
            aria-label={t('copy')}
            title={t('copy')}
            onClick={() => setCopied(onCopy())}
          >
            <svg viewBox="0 0 24 24" aria-hidden="true">
              {copied ? <path d="M20 6 9 17l-5-5" /> : <path d="M9 9h12v12H9zM5 15H3V3h12v2" />}
            </svg>
            <span className="tbl-said" role="status">
              {copied ? t('copied') : ''}
            </span>
          </button>
        )}
        {isPaged && (
          <>
            <button
              type="button"
              className="tbl-foot-btn"
              aria-label={t('previous')}
              title={t('previous')}
              disabled={meta.page === 1 || busy}
              onClick={() => onRead(turned(reading, meta.page - 1))}
            >
              ‹
            </button>
            <button
              type="button"
              className="tbl-foot-btn"
              aria-label={t('next')}
              title={t('next')}
              disabled={!meta.more || busy}
              onClick={() => onRead(turned(reading, meta.page + 1))}
            >
              ›
            </button>
          </>
        )}
      </span>
    </nav>
  );
}
