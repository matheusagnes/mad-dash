import { BellRing, Download } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  NoticesBlocked,
  useAddDevice,
  useDevices,
  useRemoveDevice,
  useTestDevice,
  type Device,
} from './api';
import { isApplePhone, isInstalled, noticesWork, thisDevice } from './browser';
import { useInstall } from './install';

/** Settings › My account: the studio as an app, and the notices of alerts in this device. */
export function DevicesPanel() {
  const { t } = useTranslation('account');
  const mine = useDevices();
  const add = useAddDevice();
  const install = useInstall();
  const works = noticesWork();
  const isHere = mine.data?.devices.some(({ id }) => id === thisDevice()) ?? false;
  const mustInstall = !works && isApplePhone() && !isInstalled();

  const turnOn = (key: string) =>
    add.mutate(key, {
      onSuccess: () => toast.success(t('devices.done')),
      onError: (error) =>
        toast.error(
          error instanceof NoticesBlocked
            ? t('devices.blocked')
            : errorText(error, t('devices.failed')),
        ),
    });

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="text-base font-semibold">{t('devices.title')}</h3>
        <p className="max-w-prose text-sm text-muted-foreground">{t('devices.hint')}</p>
      </header>
      {mine.isPending && <Skeleton className="h-16 w-full max-w-sm" />}
      {mine.isError && <LoadFailed retry={() => void mine.refetch()} />}
      {mine.data !== undefined && mine.data.devices.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {mine.data.devices.map((device) => (
            <DeviceRow key={device.id} device={device} isHere={device.id === thisDevice()} />
          ))}
        </ul>
      )}
      {mustInstall && (
        <p className="max-w-prose text-sm text-muted-foreground">{t('devices.apple')}</p>
      )}
      {!works && !mustInstall && (
        <p className="max-w-prose text-sm text-muted-foreground">{t('devices.unsupported')}</p>
      )}
      <div className="flex flex-wrap gap-2 empty:hidden">
        {works && mine.data !== undefined && !isHere && (
          <Button variant="outline" disabled={add.isPending} onClick={() => turnOn(mine.data.key)}>
            <BellRing className="h-4 w-4" aria-hidden />
            {t(add.isPending ? 'devices.waiting' : 'devices.add')}
          </Button>
        )}
        {install && (
          <Button variant="outline" onClick={() => void install()}>
            <Download className="h-4 w-4" aria-hidden />
            {t('devices.install')}
          </Button>
        )}
      </div>
    </section>
  );
}

function DeviceRow({ device, isHere }: { device: Device; isHere: boolean }) {
  const { t, i18n } = useTranslation('account');
  const test = useTestDevice();
  const remove = useRemoveDevice();
  const name = device.name || t('devices.unnamed');
  return (
    <li className="flex flex-wrap items-center gap-3 px-4 py-3">
      <BellRing className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden />
      <div className="min-w-0 flex-1 basis-48">
        <p className="break-words text-sm font-medium">
          {isHere ? t('devices.here', { name }) : name}
        </p>
        <p className="text-xs text-muted-foreground">
          {[
            t('devices.added', { at: when(device.createdAt, i18n.language) }),
            device.failed
              ? t('devices.lastFailed')
              : device.lastSentAt !== null &&
                t('devices.sent', { at: when(device.lastSentAt, i18n.language) }),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
      </div>
      <Button
        size="sm"
        variant="outline"
        disabled={test.isPending}
        aria-label={t('devices.testOne', { name })}
        onClick={() =>
          test.mutate(device.id, {
            onSuccess: () => toast.success(t('devices.tested')),
            onError: (error) => toast.error(errorText(error)),
          })
        }
      >
        {t('devices.test')}
      </Button>
      <Button
        size="sm"
        variant="outline"
        disabled={remove.isPending}
        aria-label={t('devices.removeOne', { name })}
        onClick={() =>
          remove.mutate(device.id, {
            onSuccess: () => toast.success(t('devices.removed')),
            onError: (error) => toast.error(errorText(error)),
          })
        }
      >
        {t('devices.remove')}
      </Button>
    </li>
  );
}
