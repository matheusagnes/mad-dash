// What somebody who reads a dashboard asks for themselves: the dashboard by email now and then,
// and a message when a number passes a limit. It only goes to their own address.
import { Loader2, Plus, Trash2 } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { noticesApi } from '../api';
import { useNoticeChange, useNoticeMetrics, useNotices } from '../queries';
import { scheduleOf, subscriptionSchedule } from '../schedule';
import {
  ALERT_OPERATORS,
  type AlertOperator,
  type Following,
  type Notices,
  type OwnAlert,
  type ScheduleKind,
} from '../types';
import { ScheduleFields } from './ScheduleFields';

const KINDS: ScheduleKind[] = ['daily', 'weekly', 'monthly'];
/** In minutes. The server sends nothing more often than once an hour. */
const PAUSES = [60, 1440, 10080] as const;

const selectCls =
  'h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export interface NoticeCard {
  ulid: string;
  name: string;
}

interface Props {
  dashboard: string;
  /** The ones that may be asked about. */
  cards: NoticeCard[];
  /** Where the form of a number starts. */
  card?: string;
  /** What is chosen on the screen now. */
  filters: Record<string, string>;
  onClose: () => void;
  onCloseAutoFocus?: (event: Event) => void;
}

export function NoticesDialog({ onClose, onCloseAutoFocus, ...about }: Props) {
  const { t } = useTranslation('notifications');
  const notices = useNotices(about.dashboard);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        className="max-h-[85vh] max-w-xl overflow-y-auto"
        onCloseAutoFocus={onCloseAutoFocus}
      >
        <DialogHeader>
          <DialogTitle>{t('own.title')}</DialogTitle>
          <DialogDescription>
            {notices.data ? t('own.hint', { email: notices.data.email }) : t('own.hintShort')}
          </DialogDescription>
        </DialogHeader>
        {notices.isPending && <Skeleton className="h-48" />}
        {notices.isError && (
          <div role="alert" className="space-y-2 text-sm">
            <p>{errorText(notices.error, t('errors.loadFailed'))}</p>
            <Button variant="outline" size="sm" onClick={() => void notices.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {notices.data && (
          <div className="space-y-6">
            <Numbers {...about} alerts={notices.data.alerts} />
            <ByEmail
              key={notices.data.subscription ? 'saved' : 'new'}
              dashboard={about.dashboard}
              filters={about.filters}
              notices={notices.data}
            />
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

function ByEmail({
  dashboard,
  filters: onScreen,
  notices: { subscription, formats },
}: {
  dashboard: string;
  filters: Record<string, string>;
  notices: Notices;
}) {
  const { t } = useTranslation('notifications');
  const [schedule, setSchedule] = useState(() => scheduleOf(subscription));
  const [enabled, setEnabled] = useState(subscription?.enabled ?? true);
  const [onlyWithRows, setOnlyWithRows] = useState(subscription?.onlyWithRows ?? false);
  const [attachments, setAttachments] = useState<Following['attachments']>(
    subscription?.attachments ?? [],
  );
  const [filters, setFilters] = useState(subscription?.filters ?? {});
  const save = useNoticeChange(dashboard, () =>
    noticesApi.follow(dashboard, {
      ...subscriptionSchedule(schedule),
      enabled,
      onlyWithRows,
      attachments,
      filters,
    }),
  );
  const stop = useNoticeChange(dashboard, () => noticesApi.unfollow(dashboard));
  const failed = (error: Error) => toast.error(errorText(error, t('errors.saveFailed')));
  const submit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate(undefined, { onSuccess: () => toast.success(t('own.saved')), onError: failed });
  };
  const count = Object.keys(filters).length;
  const isBusy = save.isPending || stop.isPending;

  return (
    <form className="space-y-3 border-t pt-4" aria-labelledby="own-email" onSubmit={submit}>
      <div className="flex items-center justify-between gap-3">
        <h3 id="own-email" className="text-sm font-semibold">
          {t('own.email')}
        </h3>
        {subscription && (
          <Switch
            checked={enabled}
            onCheckedChange={setEnabled}
            aria-label={t('subscriptions.enabledLabel')}
          />
        )}
      </div>
      <ScheduleFields
        idPrefix="own"
        kinds={KINDS}
        value={schedule}
        onChange={(changed) => setSchedule((before) => ({ ...before, ...changed }))}
      />
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        <span>{count > 0 ? t('own.filters', { count }) : t('own.noFilters')}</span>
        {Object.keys(onScreen).length > 0 && (
          <Button type="button" variant="link" size="sm" onClick={() => setFilters(onScreen)}>
            {t('own.useFilters')}
          </Button>
        )}
        {count > 0 && (
          <Button type="button" variant="link" size="sm" onClick={() => setFilters({})}>
            {t('own.clearFilters')}
          </Button>
        )}
      </div>
      {formats.length > 0 && (
        <fieldset className="flex flex-wrap gap-4 text-xs">
          <legend className="mb-1 font-medium">{t('own.files')}</legend>
          {formats.map((format) => (
            <label key={format} className="flex items-center gap-2">
              <Checkbox
                checked={attachments.includes(format)}
                onCheckedChange={(checked) =>
                  setAttachments((before) =>
                    checked === true ? [...before, format] : before.filter((one) => one !== format),
                  )
                }
              />
              {t(`channels:attachments.${format}`)}
            </label>
          ))}
        </fieldset>
      )}
      <label className="flex items-center gap-2 text-xs">
        <Checkbox
          checked={onlyWithRows}
          onCheckedChange={(checked) => setOnlyWithRows(checked === true)}
        />
        {t('subscriptions.onlyWithRows')}
      </label>
      {subscription?.delivery && (
        <p className="text-xs text-muted-foreground">
          {t(`deliveryHealth.status.${subscription.delivery.status}`)}
        </p>
      )}
      <div className="flex justify-end gap-2">
        {subscription && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={isBusy}
            onClick={() => stop.mutate(undefined, { onError: failed })}
          >
            {t('own.stop')}
          </Button>
        )}
        <Button type="submit" size="sm" disabled={isBusy}>
          {save.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />}
          {t(subscription ? 'common:save' : 'own.start')}
        </Button>
      </div>
    </form>
  );
}

function Numbers({
  dashboard,
  cards,
  card,
  alerts,
}: Pick<Props, 'dashboard' | 'cards' | 'card'> & { alerts: OwnAlert[] }) {
  const { t, i18n } = useTranslation('notifications');
  const [isAdding, setIsAdding] = useState(card !== undefined);
  const turn = useNoticeChange(dashboard, (alert: OwnAlert) =>
    noticesApi.turn(dashboard, alert.ulid, !alert.enabled),
  );
  const remove = useNoticeChange(dashboard, (ulid: string) => noticesApi.remove(dashboard, ulid));
  const failed = (error: Error) => toast.error(errorText(error, t('errors.saveFailed')));
  const say = (alert: OwnAlert) =>
    t('own.when', {
      metric: alert.metricPath,
      operator: t(`operator.${alert.operator}`),
      threshold: alert.threshold.toLocaleString(i18n.language),
    });

  return (
    <section className="space-y-3" aria-labelledby="own-numbers">
      <h3 id="own-numbers" className="text-sm font-semibold">
        {t('own.numbers')}
      </h3>
      {alerts.length === 0 && !isAdding && (
        <p className="text-xs text-muted-foreground">{t('own.noNumbers')}</p>
      )}
      <ul className="space-y-2">
        {alerts.map((alert) => (
          <li key={alert.ulid} className="flex items-center gap-3 rounded-md border p-2.5">
            <div className="min-w-0 flex-1 text-xs">
              <p className="truncate font-medium">{alert.widgetName}</p>
              <p className="break-words text-muted-foreground">{say(alert)}</p>
              {alert.evaluation && (
                <p className="text-muted-foreground">
                  {t(`health.status.${alert.evaluation.status}`)}
                </p>
              )}
            </div>
            <Switch
              checked={alert.enabled}
              disabled={turn.isPending}
              aria-label={t('alerts.toggle', { condition: say(alert) })}
              onCheckedChange={() => turn.mutate(alert, { onError: failed })}
            />
            <Button
              variant="ghost"
              size="icon"
              disabled={remove.isPending}
              aria-label={t('alerts.delete', { condition: say(alert) })}
              onClick={() => remove.mutate(alert.ulid, { onError: failed })}
            >
              <Trash2 className="h-3.5 w-3.5" aria-hidden />
            </Button>
          </li>
        ))}
      </ul>
      {isAdding ? (
        <NewNumber
          dashboard={dashboard}
          cards={cards}
          card={card}
          onDone={() => setIsAdding(false)}
        />
      ) : (
        cards.length > 0 && (
          <Button variant="outline" size="sm" onClick={() => setIsAdding(true)}>
            <Plus className="h-3.5 w-3.5" aria-hidden /> {t('own.add')}
          </Button>
        )
      )}
    </section>
  );
}

function NewNumber({
  dashboard,
  cards,
  card,
  onDone,
}: Pick<Props, 'dashboard' | 'cards' | 'card'> & { onDone: () => void }) {
  const { t } = useTranslation('notifications');
  const [widget, setWidget] = useState(card ?? '');
  const [chosen, setChosen] = useState('');
  const [operator, setOperator] = useState<AlertOperator>('gt');
  const [threshold, setThreshold] = useState('');
  const [cooldownMinutes, setCooldownMinutes] = useState<number>(1440);
  const numbers = useNoticeMetrics(dashboard, widget);
  const metrics = numbers.data?.metrics ?? [];
  const metricPath = metrics.includes(chosen) ? chosen : (metrics[0] ?? '');
  const add = useNoticeChange(dashboard, () =>
    noticesApi.add(dashboard, {
      widget,
      metricPath,
      operator,
      threshold: Number(threshold),
      aggregation: 'first',
      cooldownMinutes,
    }),
  );
  const submit = (event: FormEvent) => {
    event.preventDefault();
    add.mutate(undefined, {
      onSuccess: () => {
        toast.success(t('own.saved'));
        onDone();
      },
      onError: (error) => toast.error(errorText(error, t('errors.saveFailed'))),
    });
  };

  return (
    <form className="space-y-3 rounded-md border p-3" onSubmit={submit}>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1 sm:col-span-2">
          <Label htmlFor="own-card" className="text-xs">
            {t('own.card')}
          </Label>
          <select
            id="own-card"
            className={selectCls}
            value={widget}
            onChange={(e) => setWidget(e.target.value)}
          >
            <option value="">{t('own.chooseCard')}</option>
            {cards.map(({ ulid, name }) => (
              <option key={ulid} value={ulid}>
                {name}
              </option>
            ))}
          </select>
        </div>
        <div className="space-y-1 sm:col-span-2">
          <Label htmlFor="own-metric" className="text-xs">
            {t('own.number')}
          </Label>
          <select
            id="own-metric"
            className={selectCls}
            disabled={metrics.length === 0}
            value={metricPath}
            onChange={(e) => setChosen(e.target.value)}
          >
            {metrics.map((metric) => (
              <option key={metric} value={metric}>
                {metric}
              </option>
            ))}
          </select>
          {numbers.isError && (
            <p role="alert" className="text-xs text-destructive">
              {errorText(numbers.error, t('errors.loadFailed'))}
            </p>
          )}
          {numbers.isSuccess && metrics.length === 0 && (
            <p role="status" className="text-xs text-muted-foreground">
              {t('own.noMetrics')}
            </p>
          )}
        </div>
        <div className="space-y-1">
          <Label htmlFor="own-operator" className="text-xs">
            {t('alerts.operatorLabel')}
          </Label>
          <select
            id="own-operator"
            className={selectCls}
            value={operator}
            onChange={(e) => setOperator(e.target.value as AlertOperator)}
          >
            {ALERT_OPERATORS.map((one) => (
              <option key={one} value={one}>
                {t(`operator.${one}`)}
              </option>
            ))}
          </select>
        </div>
        <div className="space-y-1">
          <Label htmlFor="own-threshold" className="text-xs">
            {t('own.limit')}
          </Label>
          <Input
            id="own-threshold"
            type="number"
            step="any"
            required
            className="h-8 text-xs"
            value={threshold}
            onChange={(e) => setThreshold(e.target.value)}
          />
        </div>
        <div className="space-y-1 sm:col-span-2">
          <Label htmlFor="own-pause" className="text-xs">
            {t('own.pause')}
          </Label>
          <select
            id="own-pause"
            className={selectCls}
            value={cooldownMinutes}
            onChange={(e) => setCooldownMinutes(Number(e.target.value))}
          >
            {PAUSES.map((minutes) => (
              <option key={minutes} value={minutes}>
                {t(`own.pauses.${minutes}`)}
              </option>
            ))}
          </select>
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{t('own.publishedHint')}</p>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" size="sm" onClick={onDone}>
          {t('common:cancel')}
        </Button>
        <Button
          type="submit"
          size="sm"
          disabled={metricPath === '' || threshold === '' || add.isPending}
        >
          {add.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />}
          {t('own.create')}
        </Button>
      </div>
    </form>
  );
}
