// Fullscreen overlay: "Visualização" (large BlockRenderer) and "Dados" (raw
// table derived from the ALREADY-RENDERED block via blockToRows — zero extra
// request) tabs. The block comes from the store's cell cache, so opening
// fullscreen costs nothing; refresh re-renders through the same cell path.
// Esc closes.
//
// NO EXPORT here, deliberately, and that is the one place this overlay parts
// ways with its embed twin. An embed lives inside a customer's own product,
// where handing the viewer an XLSX is a feature; a public link is a URL that
// can travel anywhere, so the page shows numbers and stops there. It also
// keeps fflate (the XLSX writer) out of this bundle entirely.
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { usePublicStore } from '../store';
import { PIcon } from './icons';

export function PublicFullscreen({ widgetUlid }: { widgetUlid: string }) {
  const { t } = useTranslation('pub');
  const cell = usePublicStore((s) => s.cells[widgetUlid]);
  const dashboardName = usePublicStore((s) => s.dashboard?.name ?? '');
  const renderCell = usePublicStore((s) => s.renderCell);
  const close = usePublicStore((s) => s.closeFullscreen);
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

  return (
    <div className="efs" role="dialog" aria-modal="true" aria-label={title}>
      <div className="efs-head">
        <div className="efs-titles">
          <h2 className="efs-title">{title}</h2>
          <p className="efs-sub">{dashboardName}</p>
        </div>
        <button type="button" className="embed-btn" onClick={() => void renderCell(widgetUlid)}>
          <span className={loading ? 'ecell-spin' : undefined}>
            <PIcon name="refresh" size={12} />
          </span>
          {t('widget.refresh')}
        </button>
        <button
          type="button"
          className="ecell-btn efs-close"
          aria-label={t('fs.close')}
          onClick={close}
        >
          <PIcon name="close" size={14} />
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
