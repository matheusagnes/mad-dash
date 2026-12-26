import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { uploadsApi } from '../api';

export function UploadHistory({
  onUpdate,
}: {
  onUpdate: (table: string, mode: 'replace' | 'append') => void;
}) {
  const { t, i18n } = useTranslation('connections');
  const [expanded, setExpanded] = useState(false);
  const [page, setPage] = useState(1);
  const history = useQuery({
    queryKey: ['upload-history', page],
    queryFn: () => uploadsApi.history(page),
    enabled: expanded,
  });
  return (
    <details
      className="rounded-lg border p-3"
      onToggle={(event) => setExpanded(event.currentTarget.open)}
    >
      <summary className="cursor-pointer text-sm font-medium">{t('upload.history')}</summary>
      <div className="mt-3 space-y-3">
        {history.isPending && <p role="status">{t('upload.reviewing')}</p>}
        {history.isError && <p role="alert">{t('upload.error')}</p>}
        {history.data?.data.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('upload.noHistory')}</p>
        )}
        {history.data?.data.map((item) => (
          <article
            key={item.ulid}
            className="flex flex-wrap items-center justify-between gap-2 border-b pb-3 text-sm"
          >
            <div className="min-w-0">
              <p className="break-words font-medium">{item.table}</p>
              <p className="break-words text-xs text-muted-foreground">
                {item.fileName}
                {item.sheet ? ` · ${item.sheet}` : ''}
              </p>
              <p className="text-xs text-muted-foreground">
                {t('upload.historyEntry', {
                  count: item.rowCount,
                  date: new Date(item.createdAt).toLocaleString(i18n.language),
                })}
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" onClick={() => onUpdate(item.table, 'append')}>
                {t('upload.modeAppend')}
              </Button>
              <Button variant="outline" size="sm" onClick={() => onUpdate(item.table, 'replace')}>
                {t('upload.updateTable')}
              </Button>
            </div>
          </article>
        ))}
        <div className="flex gap-2">
          <Button variant="ghost" size="sm" disabled={page === 1} onClick={() => setPage(page - 1)}>
            {t('upload.previous')}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            disabled={page * 20 >= Number(history.data?.meta?.total ?? 0)}
            onClick={() => setPage(page + 1)}
          >
            {t('upload.next')}
          </Button>
        </div>
      </div>
    </details>
  );
}
