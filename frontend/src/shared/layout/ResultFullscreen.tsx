// Standalone reader chrome. Imports neither Studio state/styles nor export
// writers: each channel supplies only its permitted download actions.
import { ReaderInfo } from './ReaderInfo';
import * as Dialog from '@radix-ui/react-dialog';
import * as Menu from '@radix-ui/react-dropdown-menu';
import * as Tabs from '@radix-ui/react-tabs';
import { useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { blockToRows } from '../blocks/blockToRows';
import { columnFormats, readRows } from '../blocks/read-rows';
import type { Block } from '../blocks/types';
import type { FilterLike } from '../filters/filters';
import { cardFailure } from '../filters/texts';
import { PointedBlock } from '../points/PointedBlock';
import { PointPath } from '../points/PointPath';
import { isPart, type TableMeta, type TableReader } from '../table/reading';

type Rows = NonNullable<ReturnType<typeof blockToRows>> & {
  formats: ReturnType<typeof columnFormats>;
};
interface DownloadAction {
  label: string;
  icon: ReactNode;
  run: (data: Rows, title: string) => void | Promise<void>;
}
interface Props {
  namespace: 'embed' | 'pub';
  /** The card that it is of, by its `data-widget`. */
  card: string;
  dashboardName: string;
  result?: {
    name?: string;
    block?: Block;
    meta?: { table?: TableMeta; [key: string]: unknown };
    status: 'loading' | 'ready' | 'error';
    /** The code of the failure, for the text of it. */
    error?: string;
  };
  refresh: () => void;
  close: () => void;
  icons: { refresh: ReactNode; close: ReactNode; download?: ReactNode };
  downloads?: DownloadAction[];
  table: TableReader;
  /** The ones that the visitor may change, for a click on a number. */
  filters: FilterLike[];
  onFilter: (values: Record<string, string>) => void;
  /** The block with the rows of the other pages, for a download. */
  whole?: () => Promise<Block | undefined>;
}

/**
 * Where the focus goes back to. A screen that got narrower in the meantime drew the cards again, so
 * the button that was pressed may be another one now, in the same card and with the same name.
 */
function openerIn(card: string, opener: HTMLElement | null): HTMLElement | null {
  if (opener?.isConnected && opener !== document.body) return opener;
  const label = opener?.getAttribute('aria-label');
  const again = [...document.querySelectorAll('[data-widget]')].find(
    (one) => one.getAttribute('data-widget') === card,
  );
  const button = [...(again?.querySelectorAll('button') ?? [])].find(
    (one) => one.getAttribute('aria-label') === label,
  );
  return button ?? document.querySelector<HTMLElement>('.embed-app');
}

export function ResultFullscreen({
  namespace,
  card,
  dashboardName,
  result,
  refresh,
  close,
  icons,
  downloads = [],
  table,
  filters,
  onFilter,
  whole,
}: Props) {
  const { t } = useTranslation(namespace);
  const [tab, setTab] = useState('viz');
  const [opener] = useState(() =>
    document.activeElement instanceof HTMLElement ? document.activeElement : null,
  );
  const closeRef = useRef<HTMLButtonElement>(null);
  const block = result?.block;
  const data = useMemo(() => (block ? blockToRows(block) : null), [block]);
  const read = useMemo(() => (tab === 'data' && block ? readRows(block) : null), [tab, block]);
  const title = result?.name || t('widget.expand');
  const loading = !result || result.status === 'loading';
  const failed = result?.status === 'error';
  const readable = block !== undefined && !failed;
  const downloadable = !!data && result?.status === 'ready';
  const [undone, setUndone] = useState(false);
  const download = async (action: DownloadAction) => {
    setUndone(false);
    try {
      const all = isPart(result?.meta?.table) ? await whole?.() : block;
      const rows = all && blockToRows(all);
      if (rows) await action.run({ ...rows, formats: columnFormats(all, rows.rows) }, title);
    } catch {
      setUndone(true);
    }
  };

  return (
    <Dialog.Root
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="efs-backdrop" />
        <Dialog.Content
          className="efs"
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            closeRef.current?.focus();
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            openerIn(card, opener)?.focus();
          }}
        >
          <header className="efs-head">
            <div className="efs-titles">
              <Dialog.Title className="efs-title">{title}</Dialog.Title>
              <Dialog.Description className="efs-sub">{dashboardName}</Dialog.Description>
            </div>
            <button type="button" className="embed-btn" disabled={loading} onClick={refresh}>
              <span className={loading ? 'ecell-spin' : undefined}>{icons.refresh}</span>
              {t('widget.refresh')}
            </button>
            {data && downloads.length > 0 && (
              <Menu.Root>
                <Menu.Trigger asChild>
                  <button type="button" className="embed-btn">
                    {icons.download}
                    {t('fs.downloads')}
                  </button>
                </Menu.Trigger>
                <Menu.Portal>
                  <Menu.Content className="efs-menu" align="end" sideOffset={4}>
                    {downloads.map((action) => (
                      <Menu.Item
                        key={action.label}
                        className="efs-menu-item"
                        disabled={!downloadable}
                        onSelect={() => {
                          if (downloadable) void download(action);
                        }}
                      >
                        {action.icon}
                        {action.label}
                      </Menu.Item>
                    ))}
                  </Menu.Content>
                </Menu.Portal>
              </Menu.Root>
            )}
            <Dialog.Close asChild>
              <button
                ref={closeRef}
                type="button"
                className="ecell-btn efs-close"
                aria-label={t('fs.close')}
              >
                {icons.close}
              </button>
            </Dialog.Close>
          </header>
          <Tabs.Root
            value={tab === 'data' && !data ? 'viz' : tab}
            onValueChange={setTab}
            className="efs-content"
          >
            {block && result?.status === 'ready' && (
              <ReaderInfo block={block} notes={result.meta?.readerNotes} />
            )}
            <Tabs.List className="efs-tabs" aria-label={t('widget.expand')}>
              <Tabs.Trigger value="viz" className="efs-tab">
                {t('fs.viz')}
              </Tabs.Trigger>
              {data && (
                <Tabs.Trigger value="data" className="efs-tab">
                  {t('fs.data')}
                </Tabs.Trigger>
              )}
            </Tabs.List>
            {loading && (
              <p role="status" className="efs-status">
                {t('fs.refreshing')}
              </p>
            )}
            {undone && (
              <p role="alert" className="efs-error">
                {t('widget.error')}
              </p>
            )}
            {failed && (
              <p role="alert" className="efs-error">
                {t(cardFailure(result?.error) ?? 'widget.error')}
              </p>
            )}
            <Tabs.Content value="viz" className="efs-body" aria-busy={loading}>
              <div className="efs-stage cell-block">
                <PointPath reading={table.reading} onRead={table.onRead} />
                {readable && block && (
                  <PointedBlock
                    block={block}
                    meta={result?.meta}
                    table={table}
                    drill={null}
                    filters={filters}
                    onFilter={onFilter}
                  />
                )}
              </div>
            </Tabs.Content>
            <Tabs.Content value="data" className="efs-body" aria-busy={loading}>
              {readable && data && (
                <div
                  className="efs-datawrap"
                  role="region"
                  aria-label={t('fs.dataFor', { name: title })}
                  tabIndex={0}
                >
                  <table className="tbl">
                    <caption className="efs-caption">{t('fs.dataFor', { name: title })}</caption>
                    <thead>
                      <tr>
                        {data.headers.map((header, i) => (
                          <th key={i} scope="col">
                            {header || t('fs.column', { index: i + 1 })}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {read?.rows.map((row, i) => (
                        <tr key={i}>
                          {row.map((cell, j) => (
                            <td key={j} className={cell.isNumber ? 'r' : undefined}>
                              {cell.text}
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Tabs.Content>
          </Tabs.Root>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
