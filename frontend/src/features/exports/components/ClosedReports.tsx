// The files of a widget that were kept as they were made.
import { Download, Loader2, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { downloadBlob } from '@/lib/download';
import { exportFileName } from '@/shared/export/filename';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { type ClosedReport, exportsApi } from '../api';
import { useClosedReports, useDeleteClosedReport } from '../queries';
import { useMessage } from '../useMessage';

export function ClosedReports({ widget }: { widget: string }) {
  const { t } = useTranslation('exports');
  const { data, isError, refetch } = useClosedReports(widget);

  if (isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 border-t pt-4 text-sm">
        {t('closed.failed')}
        <Button variant="outline" size="sm" onClick={() => void refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  if (!data?.reports.length) return null;
  return (
    <section aria-label={t('closed.title')} className="min-w-0 border-t pt-4">
      <h3 className="mb-2 text-sm font-medium">{t('closed.title')}</h3>
      <ul className="max-h-96 divide-y overflow-y-auto">
        {data.reports.map((report) => (
          <Report key={report.ulid} widget={widget} report={report} mayDelete={data.mayClose} />
        ))}
      </ul>
    </section>
  );
}

function Report({
  widget,
  report,
  mayDelete,
}: {
  widget: string;
  report: ClosedReport;
  mayDelete: boolean;
}) {
  const { t, i18n } = useTranslation('exports');
  const [saving, setSaving] = useState(false);
  const [asking, setAsking] = useState(false);
  const remove = useDeleteClosedReport(widget);
  const message = useMessage();
  const name = `${report.name} (${report.format.toUpperCase()})`;

  const save = async () => {
    setSaving(true);
    try {
      downloadBlob(
        await exportsApi.closedFile(widget, report.ulid),
        `${exportFileName(report.name)}.${report.format}`,
      );
    } catch (error) {
      toast.error(message(error));
    } finally {
      setSaving(false);
    }
  };

  return (
    <li className="flex flex-wrap items-center gap-2 py-2">
      <div className="min-w-0 flex-1 space-y-1 max-sm:basis-52">
        <p className="truncate text-sm">{name}</p>
        <p className="text-xs text-muted-foreground">
          {t(report.closedBy ? 'closed.by' : 'closed.byNobody', {
            rows: report.rows.toLocaleString(i18n.language),
            who: report.closedBy?.name,
            when: new Date(report.closedAt).toLocaleDateString(i18n.language),
          })}
        </p>
        {report.filters.length > 0 && (
          <p className="break-words text-xs text-muted-foreground">
            {t('closed.filters', { filters: report.filters.join(' · ') })}
          </p>
        )}
        {report.truncated && <p className="text-xs text-muted-foreground">{t('truncated')}</p>}
      </div>
      <Button
        variant="outline"
        size="sm"
        className="max-sm:min-h-11"
        disabled={saving}
        aria-label={t('downloadNamed', { name })}
        onClick={() => void save()}
      >
        {saving ? (
          <Loader2 aria-hidden className="h-4 w-4 animate-spin motion-reduce:animate-none" />
        ) : (
          <Download aria-hidden className="h-4 w-4" />
        )}
        {t('download')}
      </Button>
      {mayDelete && (
        <Button
          variant="ghost"
          size="icon"
          className="shrink-0 max-sm:h-11 max-sm:w-11"
          disabled={remove.isPending}
          aria-label={t('deleteNamed', { name })}
          onClick={() => setAsking(true)}
        >
          <Trash2 aria-hidden className="h-4 w-4" />
        </Button>
      )}
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('closed.deleteTitle', { name: report.name })}</AlertDialogTitle>
            <AlertDialogDescription>{t('closed.deleteText')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() =>
                remove.mutate(report.ulid, { onError: (error) => toast.error(message(error)) })
              }
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </li>
  );
}
