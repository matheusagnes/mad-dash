import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { useKeyUsage, type ApiKey, type KeyResource } from './api';

/** What a key asked for in the last 30 days. */
export function KeyUsageDialog({ apiKey, onClose }: { apiKey: ApiKey; onClose: () => void }) {
  const { t, i18n } = useTranslation('apiKeys');
  const query = useKeyUsage(apiKey.id);
  const number = new Intl.NumberFormat(i18n.language);
  const day = new Intl.DateTimeFormat(i18n.language, {
    day: '2-digit',
    month: 'short',
    timeZone: 'UTC',
  });
  const most = Math.max(1, ...(query.data?.days ?? []).map((one) => one.requests));

  const named = (scope: string) => {
    if (scope === '') return t('scopeOther');
    const [resource, level] = scope.split(':') as [KeyResource, 'read' | 'write'];
    return `${t(`resources.${resource}`)}: ${t(`scopeLevels.${level}`)}`;
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('usageTitle', { name: apiKey.name })}</DialogTitle>
          <DialogDescription className="pr-8">{t('usageHint')}</DialogDescription>
        </DialogHeader>
        {query.isPending && <Skeleton className="h-40 w-full" />}
        {query.isError && (
          <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
            {t('usageFailed')}
            <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {query.data !== undefined && query.data.scopes.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('usageEmpty')}</p>
        )}
        {query.data !== undefined && query.data.scopes.length > 0 && (
          <>
            <div>
              <ol className="flex h-24 items-end gap-px" aria-label={t('usageDays')}>
                {query.data.days.map((one) => {
                  const said = t('usageDay', {
                    day: day.format(new Date(one.day)),
                    requests: number.format(one.requests),
                  });
                  return (
                    <li key={one.day} title={said} className="flex h-full flex-1 items-end">
                      <span className="sr-only">{said}</span>
                      <span
                        aria-hidden="true"
                        className="w-full rounded-t-sm bg-primary"
                        style={{
                          height: one.requests === 0 ? 1 : `${(one.requests / most) * 100}%`,
                        }}
                      />
                    </li>
                  );
                })}
              </ol>
              <p
                aria-hidden="true"
                className="mt-1 flex justify-between text-xs text-muted-foreground"
              >
                <span>{day.format(new Date(query.data.days[0].day))}</span>
                <span>{day.format(new Date(query.data.days.at(-1)!.day))}</span>
              </p>
            </div>
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead className="text-left text-xs text-muted-foreground">
                  <tr>
                    <th scope="col" className="py-2 pr-3 font-medium">
                      {t('usagePart')}
                    </th>
                    {(['requests', 'refused', 'failed'] as const).map((column) => (
                      <th key={column} scope="col" className="py-2 pl-3 text-right font-medium">
                        {t(`usageColumns.${column}`)}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {query.data.scopes.map((one) => (
                    <tr key={one.scope}>
                      <th scope="row" className="py-2 pr-3 text-left font-normal">
                        {named(one.scope)}
                      </th>
                      <td className="py-2 pl-3 text-right tabular-nums">
                        {number.format(one.requests)}
                      </td>
                      <td className="py-2 pl-3 text-right tabular-nums">
                        {number.format(one.refused)}
                      </td>
                      <td className="py-2 pl-3 text-right tabular-nums">
                        {number.format(one.failed)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
