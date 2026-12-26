import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { errorText } from '@/lib/error-text';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { usePython, useTurnPython } from '../queries';

/** Settings › Security: whether code that people wrote may make tables of the lake. */
export function PythonPanel() {
  const { t } = useTranslation('transforms');
  const python = usePython();
  const turn = useTurnPython();
  // Where nothing can run it, there is nothing to turn on.
  if (python.data && !python.data.installed && !python.data.enabled) return null;

  return (
    <section className="flex flex-col gap-4">
      <h3 className="text-base font-semibold">{t('python.panel')}</h3>
      {python.isPending && <Skeleton className="h-16 w-full" />}
      {python.isError && <LoadFailed retry={() => void python.refetch()} />}
      {python.data && (
        <label className="flex items-start justify-between gap-4 rounded-md border p-3">
          <span className="flex flex-col gap-1">
            <span className="text-sm font-medium">{t('python.allow')}</span>
            <span className="text-sm text-muted-foreground">{t('python.allowHint')}</span>
          </span>
          <Switch
            checked={python.data.enabled}
            disabled={turn.isPending}
            onCheckedChange={(on) =>
              turn.mutate(on, {
                onSuccess: () => toast.success(t(on ? 'python.on' : 'python.off')),
                onError: (error) => toast.error(errorText(error)),
              })
            }
          />
        </label>
      )}
    </section>
  );
}
