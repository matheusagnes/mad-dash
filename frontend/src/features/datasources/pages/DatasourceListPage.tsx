/**
 * /connections — cards grid of the organization's datasources with loading
 * skeletons, an error state with retry, and an empty state CTA.
 *
 * "Upload spreadsheet" sits beside "New connection" because it IS the other way to
 * get data in: it provisions the organization's managed "Uploads" source on
 * first use, so a user with a spreadsheet never has to know what a connection
 * string is.
 */
import { Database, Plus, Upload } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { CsvUploadDialog } from '@/features/uploads/components/CsvUploadDialog';
import { useCurrentRole } from '@/features/organizations/queries';
import { ConnectionCard } from '../components/ConnectionCard';
import { useDatasources } from '../queries';

export function DatasourceListPage() {
  const { t } = useTranslation('connections');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { t: tHelp } = useTranslation('help');
  const query = useDatasources();
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const [uploadOpen, setUploadOpen] = useState(false);

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-foreground">{t('title')}</h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {canEdit && (
          <div className="flex flex-wrap items-center gap-2">
            <Button asChild variant="ghost">
              <Link to="/connections/sent">{t('sent.title')}</Link>
            </Button>
            <Button variant="outline" onClick={() => setUploadOpen(true)}>
              <Upload aria-hidden className="h-4 w-4" />
              {t('upload.button')}
            </Button>
            <Button asChild>
              <Link to="/connections/new">
                <Plus aria-hidden className="h-4 w-4" />
                {t('new')}
              </Link>
            </Button>
          </div>
        )}
      </header>

      {query.isPending && (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3" aria-hidden>
          <Skeleton className="h-36" />
          <Skeleton className="h-36" />
          <Skeleton className="h-36" />
        </div>
      )}

      {query.isError && (
        <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-6">
          <p role="alert" className="text-sm font-medium text-destructive">
            {query.error instanceof ApiError
              ? tErrors(query.error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected')}
          </p>
          <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
            {tCommon('retry')}
          </Button>
        </div>
      )}

      {query.isSuccess &&
        (query.data.length === 0 ? (
          <EmptyState
            icon={Database}
            title={t('empty.title')}
            description={t(canEdit ? 'empty.description' : 'empty.viewerDescription')}
            hint={canEdit ? tHelp('empty.connections.hint') : undefined}
            action={
              canEdit && (
                <Button asChild>
                  <Link to="/connections/new">{t('empty.action')}</Link>
                </Button>
              )
            }
            secondaryAction={
              // The cheaper way in: a spreadsheet needs no host, no port and
              // no credentials, and it provisions the managed source itself.
              canEdit && (
                <Button variant="ghost" onClick={() => setUploadOpen(true)}>
                  <Upload aria-hidden className="h-4 w-4" />
                  {t('upload.button')}
                </Button>
              )
            }
          />
        ) : (
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {query.data.map((dataSource) => (
              <ConnectionCard key={dataSource.ulid} dataSource={dataSource} />
            ))}
          </div>
        ))}

      {/* Mounted only while open — the preview parser and its state die with it. */}
      {canEdit && uploadOpen && <CsvUploadDialog open={uploadOpen} onOpenChange={setUploadOpen} />}
    </div>
  );
}
