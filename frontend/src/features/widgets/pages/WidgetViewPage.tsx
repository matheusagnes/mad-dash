import { ReaderInfo } from '@/shared/layout/ReaderInfo';
import { useState } from 'react';
import { Link, useParams } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Compass, FileSpreadsheet, RefreshCw } from 'lucide-react';
import { useSessionStore } from '@/features/auth/session-store';
import { useMayDownload } from '@/features/downloads/api';
import { ExportModal } from '@/features/exports/components/ExportModal';
import { useCurrentRole } from '@/features/organizations/queries';
import { useReadableWidget } from '@/features/dashboards/lib/reader';
import { stableParamsKey } from '@/features/dashboards/lib/params';
import { PointedBlock } from '@/shared/points/PointedBlock';
import { PointPath } from '@/shared/points/PointPath';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { ApiError, errorKey } from '@/lib/http';
import { useWidget } from '../queries';
import type { Widget } from '../types';
import { ResultFreshness } from '../components/ResultFreshness';

/** A readable saved analysis for every authorized member, without mounting an editor. */
export function WidgetViewPage() {
  const { ulid } = useParams();
  const { t } = useTranslation('builder');
  const widget = useWidget(ulid);
  if (widget.isPending) return <Skeleton className="h-64 w-full" />;
  if (!widget.data || widget.isError)
    return (
      <div role="alert">
        <p>{t('reader.unavailable')}</p>
        <Button variant="outline" onClick={() => void widget.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  return <AnalysisReader key={widget.data.ulid} widget={widget.data} />;
}

function AnalysisReader({ widget }: { widget: Widget }) {
  const { t } = useTranslation('builder');
  const { role } = useCurrentRole();
  const [values, setValues] = useState<Record<string, string>>({});
  const [params, setParams] = useState<Record<string, string>>({});
  const [isExporting, setExporting] = useState(false);
  const demo = useSessionStore((s) => s.user?.demo);
  const mayDownload = useMayDownload();
  const { query, table, retry } = useReadableWidget({
    widget: widget.ulid,
    params,
    paramsKey: stableParamsKey(params),
  });
  const rows = query.data ? blockToRows(query.data.block) : null;
  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <Link className="text-sm text-primary hover:underline" to="/widgets">
            {t('back')}
          </Link>
          <h1 className="mt-2 break-words text-2xl font-semibold">{widget.name}</h1>
          {widget.description && (
            <p className="mt-2 whitespace-pre-line text-sm text-muted-foreground">
              {widget.description}
            </p>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={query.isFetching} onClick={retry}>
            <RefreshCw aria-hidden className="h-4 w-4" />
            {t('reader.refresh')}
          </Button>
          {query.data?.meta.table && !demo && mayDownload && (
            <Button variant="outline" onClick={() => setExporting(true)}>
              <FileSpreadsheet aria-hidden className="h-4 w-4" />
              {t('exports:open')}
            </Button>
          )}
          {widget.kind === 'model' && !widget.dashboard && (
            <Button asChild variant="outline">
              <Link to={`/explore?question=${widget.ulid}`}>
                <Compass aria-hidden className="h-4 w-4" />
                {t('explore:fromQuestion.action')}
              </Link>
            </Button>
          )}
          {role !== null &&
            role !== 'viewer' &&
            !widget.withheld &&
            widget.permissions?.canEdit !== false && (
              <Button asChild>
                <Link to={`/widgets/${widget.ulid}/edit`}>{t('reader.edit')}</Link>
              </Button>
            )}
        </div>
      </header>
      {widget.withheld && (
        <p role="status" className="rounded-lg border p-3 text-sm">
          {t('common:withheld')}
        </p>
      )}
      {isExporting && (
        <ExportModal
          asked={{ widget: widget.ulid, params, reading: table.reading }}
          onClose={() => setExporting(false)}
        />
      )}
      {!!widget.params?.length && (
        <form
          className="flex flex-wrap items-end gap-3 rounded-lg border p-4"
          onSubmit={(event) => {
            event.preventDefault();
            setParams(
              Object.fromEntries(Object.entries(values).filter(([, value]) => value !== '')),
            );
          }}
        >
          {widget.params.map((param) => (
            <div key={param.name} className="min-w-0 space-y-2">
              <Label htmlFor={`reader-${param.name}`}>{param.label || param.name}</Label>
              <Input
                id={`reader-${param.name}`}
                value={values[param.name] ?? ''}
                onChange={(event) => setValues({ ...values, [param.name]: event.target.value })}
              />
            </div>
          ))}
          <Button type="submit">{t('reader.apply')}</Button>
        </form>
      )}
      {query.isError && (
        <div role="alert" className="rounded-lg border border-destructive/30 p-4 text-sm">
          {query.error instanceof ApiError
            ? t(`errors:${errorKey(query.error)}`, { defaultValue: t('reader.failed') })
            : t('reader.failed')}
        </div>
      )}
      {query.isPending && <Skeleton className="h-96 w-full" />}
      {query.isFetching && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('common:loading')}
        </p>
      )}
      {query.data && !query.isError && (
        <>
          <ResultFreshness meta={query.data.meta} />
          <ReaderInfo block={query.data.block} notes={query.data.meta.readerNotes} />
          <section
            aria-label={t('tabs.viz')}
            className="cell-block md-blocks min-h-80 overflow-hidden rounded-xl border bg-card p-4"
          >
            <PointPath reading={table.reading} onRead={table.onRead} />
            <PointedBlock
              block={query.data.block}
              meta={query.data.meta}
              table={table}
              drill={null}
              filters={[]}
              onFilter={() => {}}
            />
          </section>
          {rows && (
            <details className="rounded-xl border bg-card p-4">
              <summary className="cursor-pointer rounded font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
                {t('reader.table')}
              </summary>
              <div className="mt-3 max-h-96 overflow-auto">
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr>
                      {rows.headers.map((header, i) => (
                        <th key={i} scope="col" className="border-b p-2">
                          {header}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {rows.rows.map((row, i) => (
                      <tr key={i}>
                        {row.map((cell, j) => (
                          <td key={j} className="border-b p-2">
                            {String(cell)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </details>
          )}
        </>
      )}
    </div>
  );
}
