/**
 * Dashboard › Cache — the per-dashboard policy plus "Aquecer agora".
 *
 * Mounted only while open, so the policy query fires on demand.
 *
 * The warm button runs the real thing INLINE (the server renders every
 * published cell) and reports back how many cells were warmed and how many
 * failed. That honesty is the point: a dashboard with one broken connection
 * should say "19 de 20 aquecidos", not claim success — and the failure count
 * is exactly what tells an editor to go look at the cell that is red anyway.
 */
import { Flame, Loader2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  useDashboardCachePolicy,
  useUpdateDashboardCachePolicy,
  useWarmDashboard,
} from '../queries';
import type { CachePolicyPayload } from '../types';
import { CachePolicyForm } from './CachePolicyForm';
import { ClearCacheButton } from './ClearCacheButton';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboardUlid: string;
}

export function DashboardCacheModal({ open, onOpenChange, dashboardUlid }: Props) {
  const { t, i18n } = useTranslation('cache');
  const { t: tErrors } = useTranslation('errors');
  const query = useDashboardCachePolicy(dashboardUlid, open);
  const update = useUpdateDashboardCachePolicy(dashboardUlid);
  const warm = useWarmDashboard(dashboardUlid);

  const save = (payload: CachePolicyPayload) =>
    update.mutate(payload, { onSuccess: () => toast.success(t('saved')) });

  const runWarm = () =>
    warm.mutate(undefined, {
      onSuccess: (result) =>
        result.failed > 0
          ? toast.warning(t('warm.partial', { warmed: result.warmed, total: result.widgets }))
          : toast.success(t('warm.done', { count: result.warmed })),
      onError: (failure: unknown) =>
        toast.error(
          tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
            defaultValue: tErrors('http.unexpected'),
          }),
        ),
    });

  const warmedAt = query.data?.warmedAt ?? null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('dashboard.title')}</DialogTitle>
          <DialogDescription>{t('dashboard.subtitle')}</DialogDescription>
        </DialogHeader>

        {query.isPending || query.data === undefined ? (
          <Skeleton className="h-48 w-full" />
        ) : (
          <div className="flex flex-col gap-4">
            <CachePolicyForm
              policy={query.data.policy}
              effective={query.data.effective}
              onSave={save}
              saving={update.isPending}
              error={update.error}
              hint={t('dashboard.hint')}
            />

            <ClearCacheButton of={`dashboards/${dashboardUlid}`} />

            <div className="flex flex-col gap-2 rounded-lg border border-border p-3">
              <div>
                <h3 className="text-sm font-medium text-foreground">{t('warm.title')}</h3>
                <p className="text-xs text-muted-foreground">{t('warm.help')}</p>
              </div>

              <p role="status" className="text-xs text-muted-foreground">
                {warmedAt === null
                  ? t('warm.never')
                  : t('warm.lastAt', {
                      at: new Date(warmedAt).toLocaleString(i18n.language, {
                        day: '2-digit',
                        month: 'short',
                        hour: '2-digit',
                        minute: '2-digit',
                      }),
                    })}
              </p>

              <div>
                <Button variant="outline" onClick={runWarm} disabled={warm.isPending}>
                  {warm.isPending ? (
                    <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
                  ) : (
                    <Flame className="h-4 w-4" aria-hidden="true" />
                  )}
                  {warm.isPending ? t('warm.running') : t('warm.button')}
                </Button>
              </div>

              {warm.data && (
                <p className="text-xs text-muted-foreground">
                  {t('warm.result', {
                    warmed: warm.data.warmed,
                    total: warm.data.widgets,
                    failed: warm.data.failed,
                  })}
                </p>
              )}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
