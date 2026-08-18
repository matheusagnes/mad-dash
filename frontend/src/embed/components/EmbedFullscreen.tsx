// Fullscreen overlay: "Visualização" (large BlockRenderer) and "Dados" (raw
// table derived from the ALREADY-RENDERED block via blockToRows — zero extra
// request) tabs + XLSX export (fflate, client-side). The block comes from the
// store's cell cache, so opening fullscreen costs nothing; refresh re-renders
// through the same cell path. Esc closes.
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { downloadCsv } from '@/shared/export/csv';
import { exportFileName } from '@/shared/export/filename';
import { downloadXlsx } from '@/shared/export/xlsx';
import { useEmbedStore } from '../store';
import { EIcon } from './icons';

/** Excel-safe sheet name: strips []:*?/\ and clamps to 31 chars. */
function sheetName(name: string): string {
  return (
    name
      .replace(/[[\]:*?/\\]/g, ' ')
      .replace(/\s+/g, ' ')
      .trim() || 'Data'
  ).slice(0, 31);
}

export function EmbedFullscreen({ widgetUlid }: { widgetUlid: string }) {
  const { t } = useTranslation('embed');
  const cell = useEmbedStore((s) => s.cells[widgetUlid]);
  const dashboardName = useEmbedStore((s) => s.dashboard?.name ?? '');
  const renderCell = useEmbedStore((s) => s.renderCell);
  const close = useEmbedStore((s) => s.closeFullscreen);
  const [tab, setTab] = useState<'viz' | 'data'>('viz');

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [close]);

  const block = cell?.block;
  const data = useMemo(() => (block ? blockToRows(block) : null), [block]);
  const title = cell?.name ?? '';
  const loading = cell?.status === 'loading';

  const exportXlsx = () => {
    if (!data) return;
    downloadXlsx(`${sheetName(title || 'widget')}.xlsx`, [
      { name: sheetName(title || 'Widget'), headers: data.headers, rows: data.rows },
    ]);
  };

  // PNG is studio-only on purpose (it would pull the rasterizer into this
  // bundle); CSV is pure string building over rows we already hold.
  const exportCsv = () => {
    if (!data) return;
    downloadCsv(`${exportFileName(title || 'widget')}.csv`, data.headers, data.rows);
  };

  return (
    <div className="efs" role="dialog" aria-modal="true" aria-label={title}>
      <div className="efs-head">
        <div className="efs-titles">
          <h2 className="efs-title">{title}</h2>
          <p className="efs-sub">{dashboardName}</p>
        </div>
        <button type="button" className="embed-btn" onClick={() => void renderCell(widgetUlid)}>
          <span className={loading ? 'ecell-spin' : undefined}>
            <EIcon name="refresh" size={12} />
          </span>
          {t('widget.refresh')}
        </button>
        {data && (
          <button type="button" className="embed-btn" onClick={exportXlsx}>
            <EIcon name="download" size={12} />
            {t('fs.export')}
          </button>
        )}
        {data && (
          <button type="button" className="embed-btn" onClick={exportCsv}>
            <EIcon name="file" size={12} />
            {t('fs.exportCsv')}
          </button>
        )}
        <button
          type="button"
          className="ecell-btn efs-close"
          aria-label={t('fs.close')}
          onClick={close}
        >
          <EIcon name="close" size={14} />
        </button>
      </div>

      <div className="efs-tabs">
        {(['viz', 'data'] as const).map((key) =>
          key === 'data' && !data ? null : (
            <button
              key={key}
              type="button"
              className={tab === key ? 'efs-tab on' : 'efs-tab'}
              onClick={() => setTab(key)}
            >
              {t(key === 'viz' ? 'fs.viz' : 'fs.data')}
            </button>
          ),
        )}
      </div>

      <div className="efs-body">
        {tab === 'viz' && (
          <div className="efs-stage cell-block">
            {loading && !cell?.block && (
              <div className="ecell-skel" role="status" aria-label={t('loading')}>
                <span className="eskel" style={{ width: '40%' }} />
                <span className="eskel eskel-fill" />
              </div>
            )}
            {cell?.status === 'error' && (
              <div className="ecell-error">
                <p>{cell.error ?? t('widget.error')}</p>
                <button
                  type="button"
                  className="embed-btn"
                  onClick={() => void renderCell(widgetUlid)}
                >
                  {t('retry')}
                </button>
              </div>
            )}
            {cell?.block && cell.status !== 'error' && <BlockRenderer block={cell.block} />}
          </div>
        )}
        {tab === 'data' && data && (
          <div className="efs-datawrap">
            <table className="tbl">
              <thead>
                <tr>
                  {data.headers.map((h, i) => (
                    <th key={i}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {data.rows.map((row, i) => (
                  <tr key={i}>
                    {row.map((v, j) => (
                      <td key={j}>{v}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
