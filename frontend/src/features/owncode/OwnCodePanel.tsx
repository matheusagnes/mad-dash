import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { errorText } from '@/lib/error-text';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useOwnCodeSetting, useUpdateOwnCodeSetting } from './api';

/** Settings › Security: whether the cards may run what the people of the organization wrote. */
export function OwnCodePanel() {
  const { t } = useTranslation('owncode');
  const setting = useOwnCodeSetting();
  const update = useUpdateOwnCodeSetting();

  return (
    <section className="flex flex-col gap-4">
      <h3 className="text-base font-semibold">{t('panel.title')}</h3>
      {setting.isPending && <Skeleton className="h-16 w-full" />}
      {setting.isError && <LoadFailed retry={() => void setting.refetch()} />}
      {setting.data && (
        <label className="flex items-start justify-between gap-4 rounded-md border p-3">
          <span className="flex flex-col gap-1">
            <span className="text-sm font-medium">{t('panel.name')}</span>
            <span className="text-sm text-muted-foreground">{t('panel.hint')}</span>
          </span>
          <Switch
            checked={setting.data.enabled}
            disabled={update.isPending}
            onCheckedChange={(on) =>
              update.mutate(on, {
                onSuccess: () => toast.success(t(on ? 'panel.on' : 'panel.off')),
                onError: (error) => toast.error(errorText(error, t('failed'))),
              })
            }
          />
        </label>
      )}
    </section>
  );
}
