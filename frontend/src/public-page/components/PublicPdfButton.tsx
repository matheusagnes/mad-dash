// "Exportar PDF" on a shared link.
//
// A public link is the surface a dashboard travels on — into a chat, into an
// e-mail thread, into a meeting — so the one thing its viewer cannot do today
// is take it away with them. This button does that, entirely client-side:
// the server is only asked whether it may, and the file is assembled from the blocks the page has
// already rendered.
//
// The writer is loaded on demand (`await import('@/pdf/export')`). That is not
// an optimization detail here, it is the whole reason the public bundle can
// afford the feature at all: this page ships react-dom, zustand and i18next
// and nothing else, and it stays that way until someone clicks.
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { sayingIn, sayWithDates } from '@/shared/period/describe';
import { todayIn } from '@/shared/period/period';
import { formattingLocale } from '../i18n';
import { isWidgetItem, itemsForTab, normalizeDoc } from '../lib/layout';
import { defaultValueOf } from '../lib/params';
import { usePublicStore } from '../store';
import { PIcon } from './icons';

export function PublicPdfButton() {
  const { t, i18n } = useTranslation('pub');
  const dashboard = usePublicStore((s) => s.dashboard);
  const cells = usePublicStore((s) => s.cells);
  const filterValues = usePublicStore((s) => s.filterValues);

  const wholeBlock = usePublicStore((s) => s.wholeBlock);

  const askDownload = usePublicStore((s) => s.askDownload);

  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const abort = useRef<AbortController | null>(null);

  if (!dashboard || dashboard.downloads === false) return null;

  /**
   * One section per tab; every cell that HAS a rendered block contributes its
   * table, and the cells mounted right now (the visible tab) also contribute a
   * chart image. Off-screen tabs still export — as searchable tables.
   */
  const collect = async () => {
    const doc = normalizeDoc(dashboard.layout);
    const tabs: Array<{ id: string | null; title: string | null }> =
      doc.tabs.length > 0
        ? doc.tabs.map((tab) => ({ id: tab.id, title: tab.title }))
        : [{ id: null, title: null }];

    const sections = tabs
      .map(({ id, title }) => ({
        title,
        widgets: itemsForTab(doc, id)
          .filter(isWidgetItem)
          .flatMap((item) => {
            const cell = cells[item.widget];
            if (!cell?.block) return [];
            return [
              {
                name: cell.name ?? item.widget,
                element: document.querySelector<HTMLElement>(`[data-widget="${item.widget}"]`),
                widget: item.widget,
              },
            ];
          }),
      }))
      .filter((section) => section.widgets.length > 0);

    const withRows = async ({ widget, ...one }: (typeof sections)[number]['widgets'][number]) => {
      const block = await wholeBlock(widget);
      return { ...one, table: block ? blockToRows(block) : null };
    };
    return Promise.all(
      sections.map(async (section) => ({
        ...section,
        widgets: await Promise.all(section.widgets.map(withRows)),
      })),
    );
  };

  const run = async () => {
    if (progress !== null) return;
    const controller = new AbortController();
    abort.current = controller;
    setFailed(null);
    const total = Object.values(cells).filter((cell) => cell.block).length;
    if (total === 0) return;
    setProgress({ done: 0, total });

    try {
      await askDownload('pdf');
      const sections = await collect();
      const pdf = await import('@/pdf/export');
      const locale = formattingLocale(window.location.search, navigator.language ?? '');

      await pdf.exportDashboardPdf({
        filename: `${dashboard.name.replace(/[\\/:*?"<>|]+/g, ' ').trim() || 'dashboard'}.pdf`,
        name: dashboard.name,
        generatedAt: pdf.formatGeneratedAt(new Date(), locale),
        filters: dashboard.filters
          .map((def) => ({ def, value: filterValues[def.key] ?? defaultValueOf(def) }))
          .filter(({ value }) => value !== '' && value !== '..')
          .map(({ def, value }) => ({
            label: def.label,
            value:
              def.type === 'date' || def.type === 'date_range'
                ? sayWithDates(value, todayIn(dashboard.timezone), i18n.language, sayingIn(i18n))
                : value,
          })),
        sections,
        signal: controller.signal,
        onProgress: (done, total) => setProgress({ done, total }),
        labels: {
          generatedAt: (when) => t('pdf.generatedAt', { when }),
          filters: t('pdf.filters'),
          noFilters: t('pdf.noFilters'),
          chartFailed: t('pdf.chartFailed'),
          noData: t('pdf.noData'),
          page: (page, total) => t('pdf.page', { page, total }),
          moreRows: (count) => t('pdf.moreRows', { count }),
        },
      });
    } catch (error) {
      setFailed(
        error instanceof Error && error.name === 'PdfExportCancelled'
          ? t('pdf.cancelled')
          : t('pdf.failed'),
      );
    } finally {
      abort.current = null;
      setProgress(null);
    }
  };

  if (progress !== null) {
    return (
      <span className="pub-pdf" role="status" aria-live="polite">
        <span className="pub-pdf-progress">
          {t('pdf.progress', { done: progress.done, total: progress.total })}
        </span>
        <button type="button" className="embed-btn" onClick={() => abort.current?.abort()}>
          {t('pdf.cancel')}
        </button>
      </span>
    );
  }

  return (
    <span className="pub-pdf">
      {failed !== null && (
        <span className="pub-pdf-error" role="alert">
          {failed}
        </span>
      )}
      <button type="button" className="embed-btn" onClick={() => void run()}>
        <PIcon name="file" size={12} />
        {t('pdf.button')}
      </button>
    </span>
  );
}
