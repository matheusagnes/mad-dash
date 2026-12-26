// Scheduled email digests for one dashboard.
//
// The dialog is a list + one inline form: existing subscriptions with their
// cadence, next run and an enable toggle, and below them the create/edit form.
// Mount only while open so the list query fires on demand.
//
// The cadence is edited as its PARTS (kind + hour + weekday/monthday +
// timezone) rather than as a cron expression, matching how the server stores
// and evaluates it — "every Monday at 08:00 in São Paulo" survives DST
// because the wall clock, not an offset, is what is persisted.
import { refusedRecipients } from '../mail';
import { Loader2, Mail, Pencil, Plus, Send, Trash2, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { useDashboard } from '@/features/dashboards/queries';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { toast } from '@/shared/ui/sonner';
import {
  useCreateSubscription,
  useDeleteSubscription,
  useSendSubscription,
  useSubscriptions,
  useUpdateSubscription,
} from '../queries';
import {
  SCHEDULE_KINDS,
  SUBSCRIPTION_MODES,
  type AttachmentFormat,
  type DashboardSubscription,
  type ScheduleKind,
  type SubscriptionMode,
  type SubscriptionPayload,
} from '../types';
import { AttachmentPicker } from './AttachmentPicker';
import { ChannelPicker } from './ChannelPicker';
import { RecipientsInput } from './RecipientsInput';
import { SubscriptionDeliveryStatus } from './SubscriptionDeliveryStatus';
import { SubscriptionFilters } from './SubscriptionFilters';

const MAX_RECIPIENTS = 20;

/** A shorter month uses its last day. */
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);
const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];

const inputCls =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboardUlid: string;
}

interface FormState {
  customer: string;
  mode: SubscriptionMode;
  drill: boolean;
  recipients: string[];
  channels: string[];
  attachments: AttachmentFormat[];
  filters: Record<string, string>;
  charts: boolean;
  onlyWithRows: boolean;
  subject: string;
  replyTo: string;
  scheduleKind: ScheduleKind;
  hour: number;
  weekday: number;
  monthday: number;
  timezone: string;
  enabled: boolean;
}

function browserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

function seed(subscription: DashboardSubscription | null): FormState {
  return {
    customer: subscription?.customer?.ulid ?? '',
    mode: subscription?.mode ?? 'digest',
    drill: subscription?.insight?.drill ?? true,
    recipients: subscription?.recipients ?? [],
    channels: subscription?.channels ?? [],
    attachments: subscription?.attachments ?? [],
    filters: subscription?.filters ?? {},
    charts: subscription?.charts ?? true,
    onlyWithRows: subscription?.onlyWithRows ?? false,
    subject: subscription?.subject ?? '',
    replyTo: subscription?.replyTo ?? '',
    scheduleKind: subscription?.scheduleKind ?? 'daily',
    hour: subscription?.hour ?? 8,
    weekday: subscription?.weekday ?? 1,
    monthday: subscription?.monthday ?? 1,
    timezone: subscription?.timezone ?? browserTimezone(),
    enabled: subscription?.enabled ?? true,
  };
}

function toPayload(form: FormState, perCustomer: boolean): SubscriptionPayload {
  return {
    ...(perCustomer ? { customerUlid: form.customer || null } : {}),
    mode: form.mode,
    // Sent in both modes: the server stores the choice either way, so coming
    // back to the AI report finds the drill preference where it was left.
    insight: { drill: form.drill },
    recipients: form.recipients,
    channels: form.channels,
    attachments: form.attachments,
    filters: form.filters,
    charts: form.charts,
    onlyWithRows: form.onlyWithRows,
    subject: form.subject.trim() || null,
    replyTo: form.replyTo.trim() || null,
    scheduleKind: form.scheduleKind,
    hour: form.hour,
    // Only the part that belongs to the kind is sent; the server nulls the rest.
    weekday: form.scheduleKind === 'weekly' ? form.weekday : null,
    monthday: form.scheduleKind === 'monthly' ? form.monthday : null,
    timezone: form.timezone,
    enabled: form.enabled,
  };
}

export function SubscriptionsModal({ open, onOpenChange, dashboardUlid }: Props) {
  const { t, i18n } = useTranslation('notifications');
  const { t: tDigest } = useTranslation('digest');
  const board = useDashboard(dashboardUlid);
  const listQuery = useSubscriptions(dashboardUlid, open);
  const createMutation = useCreateSubscription(dashboardUlid);
  const updateMutation = useUpdateSubscription(dashboardUlid);
  const deleteMutation = useDeleteSubscription(dashboardUlid);
  const sendMutation = useSendSubscription(dashboardUlid);

  // `null` = closed, `'new'` = create form, otherwise the ulid being edited.
  const [editing, setEditing] = useState<string | null>(null);
  const [form, setForm] = useState<FormState>(() => seed(null));
  const perCustomer = board.data?.perCustomer === true || form.customer !== '';

  const subscriptions = listQuery.data ?? [];
  const saving = createMutation.isPending || updateMutation.isPending;

  const openForm = (subscription: DashboardSubscription | null) => {
    setForm(seed(subscription));
    setEditing(subscription?.ulid ?? 'new');
  };

  const fmt = (iso: string | null) =>
    iso
      ? new Date(iso).toLocaleString(i18n.language, { dateStyle: 'short', timeStyle: 'short' })
      : '—';

  const cadenceLabel = (subscription: DashboardSubscription) => {
    const hour = `${String(subscription.hour).padStart(2, '0')}:00`;
    if (subscription.scheduleKind === 'weekly') {
      return t('schedule.weeklyAt', { day: t(`weekday.${subscription.weekday ?? 0}`), hour });
    }
    if (subscription.scheduleKind === 'monthly') {
      return t('schedule.monthlyAt', { day: subscription.monthday ?? 1, hour });
    }
    if (subscription.scheduleKind === 'hourly') return t('schedule.everyHour');
    return t('schedule.dailyAt', { hour });
  };

  /**
   * Where this one actually goes, in one line: addresses, channel count and
   * attachment formats. Channels are shown as a COUNT, not by name — the row
   * is one line and the names live in Settings › Notificações.
   */
  const destinationsLabel = (subscription: DashboardSubscription) => {
    const parts: string[] = [];
    if (subscription.recipients.length > 0) parts.push(subscription.recipients.join(', '));
    if (subscription.channels.length > 0) {
      parts.push(t('channels:picker.count', { count: subscription.channels.length }));
    }
    if (subscription.attachments.length > 0) {
      parts.push(subscription.attachments.map((format) => format.toUpperCase()).join(' + '));
    }
    const own = Object.keys(subscription.filters).length;
    if (own > 0) parts.push(t('subscriptions.filters.count', { count: own }));
    return parts.join(' · ');
  };

  const submit = () => {
    // Either destination satisfies the requirement — a subscription may go to
    // Slack only, with no mailbox involved at all.
    if (form.recipients.length === 0 && form.channels.length === 0) {
      toast.error(t('errors.noDestination'));
      return;
    }

    const done = {
      onSuccess: () => {
        toast.success(t('subscriptions.saved'));
        setEditing(null);
      },
      onError: (error: unknown) => {
        toast.error(refusedRecipients(error, t) ?? errorText(error, t('errors.saveFailed')));
      },
    };

    if (editing === 'new') {
      createMutation.mutate(toPayload(form, perCustomer), done);
    } else if (editing !== null) {
      updateMutation.mutate({ ulid: editing, payload: toPayload(form, perCustomer) }, done);
    }
  };

  const remove = (subscription: DashboardSubscription) => {
    deleteMutation.mutate(subscription.ulid, {
      onSuccess: () => toast.success(t('subscriptions.deleted')),
      onError: (error) => toast.error(errorText(error, t('errors.saveFailed'))),
    });
  };

  const sendNow = (subscription: DashboardSubscription) => {
    sendMutation.mutate(subscription.ulid, {
      onSuccess: () => toast.success(t('subscriptions.sending')),
      onError: (error) => toast.error(errorText(error, t('errors.saveFailed'))),
    });
  };

  const toggle = (subscription: DashboardSubscription, enabled: boolean) => {
    updateMutation.mutate({ ulid: subscription.ulid, payload: { enabled } });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[90vh] max-w-2xl flex-col overflow-hidden">
        <DialogHeader>
          <DialogTitle>{t('subscriptions.title')}</DialogTitle>
          <DialogDescription>{t('subscriptions.description')}</DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
          <p className="text-sm text-muted-foreground">{t('executionAccess')}</p>

          {listQuery.isPending && <Skeleton className="h-20" />}

          {listQuery.isError && (
            <p className="text-xs text-destructive">{t('errors.loadFailed')}</p>
          )}

          {listQuery.isSuccess && subscriptions.length === 0 && editing === null && (
            <p className="py-4 text-center text-xs text-muted-foreground">
              {t('subscriptions.empty')}
            </p>
          )}

          {subscriptions.length > 0 && (
            <ul className="space-y-1.5">
              {subscriptions.map((subscription) => (
                <li
                  key={subscription.ulid}
                  className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-2 rounded-md border p-2 sm:grid-cols-[auto_minmax(0,1fr)_auto]"
                >
                  <Mail className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                  <div className="min-w-0 flex-1">
                    {subscription.needsAccessReview && (
                      <p className="mb-1 text-xs text-amber-700 dark:text-amber-400">
                        {t('executionReview')}
                      </p>
                    )}
                    <p className="flex items-center gap-1.5 truncate text-xs font-medium">
                      {cadenceLabel(subscription)}
                      {subscription.mode === 'insight' && (
                        <span className="shrink-0 rounded border px-1 text-[10px] font-normal text-muted-foreground">
                          {tDigest('badge.insight')}
                        </span>
                      )}
                    </p>
                    <p className="truncate text-[10px] text-muted-foreground">
                      {subscription.customer && `${subscription.customer.name} · `}
                      {destinationsLabel(subscription)} · {subscription.timezone}
                    </p>
                    <p className="text-[10px] text-muted-foreground">
                      {subscription.enabled
                        ? t('subscriptions.nextRun', { date: fmt(subscription.nextRunAt) })
                        : t('subscriptions.paused')}{' '}
                      · {t('subscriptions.lastSent', { date: fmt(subscription.lastSentAt) })}
                    </p>
                    <SubscriptionDeliveryStatus
                      delivery={subscription.delivery}
                      dashboardUlid={dashboardUlid}
                    />
                  </div>
                  <div className="col-start-2 flex items-center gap-2 sm:col-start-auto">
                    <Switch
                      aria-label={t('subscriptions.toggle', {
                        schedule: cadenceLabel(subscription),
                      })}
                      checked={subscription.enabled}
                      onCheckedChange={(checked) => toggle(subscription, checked)}
                    />
                    <Button
                      variant="ghost"
                      size="icon"
                      title={t('subscriptions.sendNow')}
                      aria-label={t('subscriptions.sendNowNamed', {
                        schedule: cadenceLabel(subscription),
                      })}
                      disabled={sendMutation.isPending}
                      onClick={() => sendNow(subscription)}
                    >
                      <Send className="h-3.5 w-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('subscriptions.edit', { schedule: cadenceLabel(subscription) })}
                      onClick={() => openForm(subscription)}
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('subscriptions.delete', {
                        schedule: cadenceLabel(subscription),
                      })}
                      onClick={() => remove(subscription)}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
          )}

          {editing === null ? (
            <Button variant="outline" size="sm" onClick={() => openForm(null)}>
              <Plus className="h-3.5 w-3.5" /> {t('subscriptions.new')}
            </Button>
          ) : (
            <div className="space-y-3 rounded-md border p-3">
              <div className="flex items-center justify-between">
                <p className="text-xs font-semibold">
                  {editing === 'new' ? t('subscriptions.new') : t('subscriptions.editTitle')}
                </p>
                <button
                  type="button"
                  aria-label={t('subscriptions.closeForm')}
                  onClick={() => setEditing(null)}
                >
                  <X className="h-3.5 w-3.5 text-muted-foreground" />
                </button>
              </div>

              {/* What the delivery CONTAINS comes first: it changes the
                  meaning of everything below it (attachments, cadence). */}
              <div className="space-y-1.5 rounded-md border p-2.5">
                <Label htmlFor="subscription-mode" className="text-xs">
                  {tDigest('mode.label')}
                </Label>
                <select
                  id="subscription-mode"
                  className={`${inputCls} w-full`}
                  value={form.mode}
                  onChange={(e) =>
                    setForm((f) => ({ ...f, mode: e.target.value as SubscriptionMode }))
                  }
                >
                  {SUBSCRIPTION_MODES.map((mode) => (
                    <option key={mode} value={mode}>
                      {tDigest(`mode.${mode}`)}
                    </option>
                  ))}
                </select>
                <p className="text-[10px] text-muted-foreground">
                  {tDigest(form.mode === 'insight' ? 'mode.insightHint' : 'mode.digestHint')}
                </p>

                {form.mode === 'insight' && (
                  <div className="space-y-1.5 pt-1">
                    <label className="flex items-start gap-2 text-xs">
                      <input
                        type="checkbox"
                        className="mt-0.5"
                        checked={form.drill}
                        onChange={(e) => setForm((f) => ({ ...f, drill: e.target.checked }))}
                      />
                      {tDigest('insight.drill')}
                    </label>
                    <p className="text-[10px] text-muted-foreground">
                      {tDigest('insight.drillHint')}
                    </p>
                    <p className="text-[10px] text-muted-foreground">
                      {tDigest('insight.deterministic')}
                    </p>
                    <p className="text-[10px] text-muted-foreground">{tDigest('insight.noKey')}</p>
                  </div>
                )}
              </div>

              {perCustomer && (
                <ReaderChoice
                  id="subscription-customer"
                  value={form.customer}
                  none={t('customers:reader.base')}
                  label={t('customers:reader.for')}
                  hint={t(
                    form.customer ? 'customers:reader.sendHint' : 'customers:reader.baseHint',
                  )}
                  onChange={(customer) => setForm((f) => ({ ...f, customer }))}
                />
              )}

              <RecipientsInput
                idPrefix="subscription"
                max={MAX_RECIPIENTS}
                value={form.recipients}
                onChange={(recipients) => setForm((f) => ({ ...f, recipients }))}
              />

              <ChannelPicker
                idPrefix="subscription"
                value={form.channels}
                onChange={(channels) => setForm((f) => ({ ...f, channels }))}
              />

              <AttachmentPicker
                idPrefix="subscription"
                value={form.attachments}
                onChange={(attachments) => setForm((f) => ({ ...f, attachments }))}
              />

              <div className="space-y-2">
                <label className="flex items-start gap-2 text-xs">
                  <input
                    type="checkbox"
                    className="mt-0.5"
                    checked={form.charts}
                    onChange={(e) => setForm((f) => ({ ...f, charts: e.target.checked }))}
                  />
                  <span>
                    {t('subscriptions.charts')}
                    <span className="mt-0.5 block text-[11px] text-muted-foreground">
                      {t('subscriptions.chartsHint')}
                    </span>
                  </span>
                </label>
                <label className="flex items-start gap-2 text-xs">
                  <input
                    type="checkbox"
                    className="mt-0.5"
                    checked={form.onlyWithRows}
                    onChange={(e) => setForm((f) => ({ ...f, onlyWithRows: e.target.checked }))}
                  />
                  <span>
                    {t('subscriptions.onlyWithRows')}
                    <span className="mt-0.5 block text-[11px] text-muted-foreground">
                      {t('subscriptions.onlyWithRowsHint')}
                    </span>
                  </span>
                </label>
              </div>

              <SubscriptionFilters
                dashboardUlid={dashboardUlid}
                value={form.filters}
                onChange={(filters) => setForm((f) => ({ ...f, filters }))}
              />

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="subscription-subject" className="text-xs">
                    {t('subscriptions.subject')}
                  </Label>
                  <Input
                    id="subscription-subject"
                    className="h-8 text-xs"
                    maxLength={200}
                    placeholder={t('subscriptions.subjectDefault')}
                    value={form.subject}
                    onChange={(e) => setForm((f) => ({ ...f, subject: e.target.value }))}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="subscription-reply-to" className="text-xs">
                    {t('subscriptions.replyTo')}
                  </Label>
                  <Input
                    id="subscription-reply-to"
                    type="email"
                    className="h-8 text-xs"
                    maxLength={255}
                    placeholder={t('subscriptions.replyToDefault')}
                    value={form.replyTo}
                    onChange={(e) => setForm((f) => ({ ...f, replyTo: e.target.value }))}
                  />
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="subscription-kind" className="text-xs">
                    {t('schedule.kindLabel')}
                  </Label>
                  <select
                    id="subscription-kind"
                    className={`${inputCls} w-full`}
                    value={form.scheduleKind}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, scheduleKind: e.target.value as ScheduleKind }))
                    }
                  >
                    {SCHEDULE_KINDS.map((kind) => (
                      <option key={kind} value={kind}>
                        {t(`schedule.kind.${kind}`)}
                      </option>
                    ))}
                  </select>
                </div>

                {form.scheduleKind !== 'hourly' && (
                  <div className="space-y-1">
                    <Label htmlFor="subscription-hour" className="text-xs">
                      {t('schedule.hourLabel')}
                    </Label>
                    <select
                      id="subscription-hour"
                      className={`${inputCls} w-full`}
                      value={form.hour}
                      onChange={(e) => setForm((f) => ({ ...f, hour: Number(e.target.value) }))}
                    >
                      {HOURS.map((hour) => (
                        <option key={hour} value={hour}>
                          {String(hour).padStart(2, '0')}:00
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                {form.scheduleKind === 'weekly' && (
                  <div className="space-y-1">
                    <Label htmlFor="subscription-weekday" className="text-xs">
                      {t('schedule.weekdayLabel')}
                    </Label>
                    <select
                      id="subscription-weekday"
                      className={`${inputCls} w-full`}
                      value={form.weekday}
                      onChange={(e) => setForm((f) => ({ ...f, weekday: Number(e.target.value) }))}
                    >
                      {WEEKDAYS.map((day) => (
                        <option key={day} value={day}>
                          {t(`weekday.${day}`)}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                {form.scheduleKind === 'monthly' && (
                  <div className="space-y-1">
                    <Label htmlFor="subscription-monthday" className="text-xs">
                      {t('schedule.monthdayLabel')}
                    </Label>
                    <select
                      id="subscription-monthday"
                      className={`${inputCls} w-full`}
                      value={form.monthday}
                      onChange={(e) => setForm((f) => ({ ...f, monthday: Number(e.target.value) }))}
                    >
                      {MONTH_DAYS.map((day) => (
                        <option key={day} value={day}>
                          {day}
                        </option>
                      ))}
                    </select>
                    {form.monthday > 28 && (
                      <p className="text-xs text-muted-foreground">{t('schedule.shorterMonth')}</p>
                    )}
                  </div>
                )}

                <div className="space-y-1">
                  <Label htmlFor="subscription-timezone" className="text-xs">
                    {t('schedule.timezoneLabel')}
                  </Label>
                  <Input
                    id="subscription-timezone"
                    className="h-8 font-mono text-xs"
                    value={form.timezone}
                    onChange={(e) => setForm((f) => ({ ...f, timezone: e.target.value }))}
                  />
                </div>
              </div>

              <label className="flex items-center gap-2 text-xs">
                <Switch
                  aria-label={t('subscriptions.enabledLabel')}
                  checked={form.enabled}
                  onCheckedChange={(checked) => setForm((f) => ({ ...f, enabled: checked }))}
                />
                {t('subscriptions.enabledLabel')}
              </label>

              <div className="flex justify-end gap-2">
                <Button variant="outline" size="sm" onClick={() => setEditing(null)}>
                  {t('common:cancel')}
                </Button>
                <Button size="sm" onClick={submit} disabled={saving}>
                  {saving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  {t('common:save')}
                </Button>
              </div>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
