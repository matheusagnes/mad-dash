/**
 * "Gerado automaticamente — edite à vontade" — the banner the dashboard editor
 * shows above an X-ray result.
 *
 * It reads the PROVENANCE from the server rather than a URL flag, so it
 * survives a reload and a link shared with a colleague; a dashboard nobody
 * generated returns null provenance and the banner renders nothing at all
 * (this component mounts on every dashboard edit screen).
 *
 * "Descartar" is one action that trashes exactly what X-ray created — the
 * widgets, the dashboard, and the model only when X-ray minted it too.
 * Everything lands in the trash, so a mistaken discard is still recoverable.
 */
import { Loader2, Sparkles, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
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
import { useDiscardXray, useXrayRun } from '../queries';

export function XrayBanner({ dashboardUlid }: { dashboardUlid: string }) {
  const { t } = useTranslation('xray');
  const navigate = useNavigate();
  const [confirming, setConfirming] = useState(false);

  const run = useXrayRun(dashboardUlid);
  const discard = useDiscardXray();

  if (!run.data) return null;

  const onDiscard = () => {
    discard.mutate(dashboardUlid, {
      onSuccess: () => {
        setConfirming(false);
        toast.success(t('discarded'));
        void navigate('/browse');
      },
      onError: () => toast.error(t('discardFailed')),
    });
  };

  return (
    <div
      role="status"
      className="mb-4 flex flex-wrap items-center gap-3 rounded-lg border border-primary/40 bg-primary/5 px-4 py-3"
    >
      <Sparkles aria-hidden className="h-4 w-4 shrink-0 text-primary" />
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium text-foreground">{t('banner.title')}</p>
        <p className="text-xs text-muted-foreground">
          {run.data.sourceTable
            ? t('banner.fromTable', { table: run.data.sourceTable })
            : t('banner.fromModel')}
        </p>
      </div>
      {run.data.canDiscard !== false && (
        <Button variant="ghost" size="sm" onClick={() => setConfirming(true)}>
          <Trash2 className="h-4 w-4" /> {t('banner.discard')}
        </Button>
      )}

      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('discardConfirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('discardConfirm.description', {
                count: run.data.widgets.length,
                model: run.data.datasetGenerated ? t('discardConfirm.withModel') : '',
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={discard.isPending}>
              {t('discardConfirm.cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={discard.isPending}
              onClick={(event) => {
                event.preventDefault();
                onDiscard();
              }}
            >
              {discard.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
              {t('discardConfirm.confirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
