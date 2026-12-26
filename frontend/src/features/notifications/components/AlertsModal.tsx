// Threshold alert authoring uses the saved widget and the scheduler's metric names.
import { refusedRecipients } from '../mail';
import { BellRing, Loader2, Pencil, Plus, Trash2, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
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
  useAlertMetrics,
  useAlerts,
  useCreateAlert,
  useDeleteAlert,
  usePreviewAlert,
  useUpdateAlert,
} from '../queries';
import { goalLines } from '@/shared/blocks/period-goal';
import {
  ALERT_AGGREGATIONS,
  ALERT_OPERATORS,
  type AlertAggregation,
  type AlertCondition,
  type AlertOperator,
  type AlertPayload,
  ALERT_SCHEDULES,
  TABLE_FORMATS,
  type AttachmentFormat,
  type GoalStanding,
  type Schedule,
  type WidgetAlert,
} from '../types';
import { alertsApi } from '../api';
import { browserTimezone, cleanSchedule, scheduleLabel } from '../schedule';
import { AttachmentPicker } from './AttachmentPicker';
import { ChannelPicker } from './ChannelPicker';
import { GroupPicker } from './GroupPicker';
import { ScheduleFields } from './ScheduleFields';
import { SummaryField } from './SummaryField';
import { AlertEvaluationStatus } from './AlertEvaluationStatus';
import { RecipientsInput } from './RecipientsInput';

const MAX_RECIPIENTS = 20;

const OPERATOR_SYMBOLS: Record<AlertOperator, string> = {
  gt: '>',
  gte: '≥',
  lt: '<',
  lte: '≤',
  eq: '=',
};

const inputCls =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  widgetUlid: string;
  widgetName?: string;
  onCloseAutoFocus?: (event: Event) => void;
}

function GoalPreview({ value, standing }: { value: number; standing: GoalStanding }) {
  const { from, to, target, kind, ...pace } = standing;
  const gauge = { type: 'gauge', value, max: target, pace } as const;
  return goalLines({ ...gauge, goal: { field: '', from, to, target, kind } }).map(({ text }) => (
    <p key={text}>{text}</p>
  ));
}

interface FormState {
  customer: string;
  groups: string[];
  schedule: Schedule;
  once: boolean;
  attachments: AttachmentFormat[];
  summary: string;
  metricPath: string;
  operator: AlertOperator;
  threshold: string;
  aggregation: AlertAggregation;
  recipients: string[];
  channels: string[];
  cooldownMinutes: number;
  enabled: boolean;
}

function seed(alert: WidgetAlert | null): FormState {
  return {
    customer: alert?.customer?.ulid ?? '',
    metricPath: alert?.metricPath ?? '',
    operator: alert?.operator ?? 'gt',
    // Kept as a string while editing so a half-typed "1." is not clobbered.
    threshold: alert === null ? '' : String(alert.threshold),
    aggregation: alert?.aggregation ?? 'first',
    recipients: alert?.recipients ?? [],
    channels: alert?.channels ?? [],
    groups: alert?.groups ?? [],
    schedule: alert?.schedule ?? {
      kind: 'minutes',
      every: 15,
      hour: 8,
      weekday: null,
      monthday: null,
      timezone: browserTimezone(),
    },
    once: alert?.once ?? false,
    attachments: alert?.attachments ?? [],
    summary: alert?.summary ?? '',
    cooldownMinutes: alert?.cooldownMinutes ?? 60,
    enabled: alert?.enabled ?? true,
  };
}

export function AlertsModal({
  open,
  onOpenChange,
  widgetUlid,
  widgetName,
  onCloseAutoFocus,
}: Props) {
  const { t, i18n } = useTranslation('notifications');
  const listQuery = useAlerts(widgetUlid, open);
  const createMutation = useCreateAlert(widgetUlid);
  const updateMutation = useUpdateAlert(widgetUlid);
  const deleteMutation = useDeleteAlert(widgetUlid);

  const [editing, setEditing] = useState<string | null>(null);
  const [form, setForm] = useState<FormState>(() => seed(null));

  const metricsQuery = useAlertMetrics(widgetUlid, open && editing !== null);
  const previewMutation = usePreviewAlert(widgetUlid);
  const perCustomer = metricsQuery.data?.perCustomer === true || form.customer !== '';
  const isDataAge = form.aggregation === 'age_hours';
  const isRows = form.aggregation === 'rows';
  const isGoal = form.aggregation === 'goal';
  const metrics = metricsQuery.isError
    ? []
    : ((isDataAge ? metricsQuery.data?.dateMetrics : metricsQuery.data?.metrics) ?? []);
  const unit = (aggregation: AlertAggregation) =>
    aggregation === 'percent_change' || aggregation === 'of_goal'
      ? '%'
      : aggregation === 'age_hours'
        ? ' h'
        : '';
  // A saved metric that was renamed stays visible until the user chooses its
  // replacement; never silently retarget an existing rule.
  const metricPath = isRows || isGoal ? form.aggregation : form.metricPath || metrics[0] || '';
  const reads = form.customer === '' ? {} : { customerUlid: form.customer };
  const condition: AlertCondition = {
    ...reads,
    metricPath: metricPath.trim(),
    aggregation: form.aggregation,
    operator: form.operator,
    threshold: Number(form.threshold),
  };
  const conditionValid =
    condition.metricPath !== '' &&
    form.threshold.trim() !== '' &&
    Number.isFinite(condition.threshold) &&
    (!(isDataAge || isRows) || condition.threshold >= 0);
  const previewMatches =
    conditionValid && JSON.stringify(previewMutation.variables) === JSON.stringify(condition);
  const preview = previewMatches ? previewMutation.data : undefined;
  const number = (value: number) =>
    new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 6 }).format(value);

  const alerts = listQuery.data ?? [];
  const saving = createMutation.isPending || updateMutation.isPending;

  const openForm = (alert: WidgetAlert | null) => {
    previewMutation.reset();
    setForm(seed(alert));
    setEditing(alert?.ulid ?? 'new');
  };

  const fmt = (iso: string | null) =>
    iso
      ? new Date(iso).toLocaleString(i18n.language, { dateStyle: 'short', timeStyle: 'short' })
      : '—';

  const conditionLabel = (alert: WidgetAlert) =>
    alert.aggregation === 'goal'
      ? t('alerts.goalChanges')
      : alert.aggregation === 'rows'
        ? alert.operator === 'gt' && alert.threshold === 0
          ? t('alerts.anyRow')
          : t('alerts.rowsAre', {
              condition: `${OPERATOR_SYMBOLS[alert.operator]} ${alert.threshold}`,
            })
        : `${alert.metricPath} (${t(`aggregation.${alert.aggregation}`)}) ${OPERATOR_SYMBOLS[alert.operator]} ${alert.threshold}${unit(alert.aggregation)}`;

  const submit = () => {
    if (metricPath.trim() === '') {
      toast.error(t('errors.noMetric'));
      return;
    }
    // Either destination satisfies the requirement — an alert may fire into
    // Slack only, with no mailbox involved at all.
    if (form.recipients.length + form.channels.length + form.groups.length === 0) {
      toast.error(t('errors.noDestination'));
      return;
    }
    const threshold = Number(form.threshold);
    if (
      form.threshold.trim() === '' ||
      !Number.isFinite(threshold) ||
      ((isDataAge || isRows) && threshold < 0)
    ) {
      toast.error(t('errors.badThreshold'));
      return;
    }

    const payload: AlertPayload = {
      ...(perCustomer ? { customerUlid: form.customer || null } : {}),
      metricPath: metricPath.trim(),
      operator: form.operator,
      threshold,
      aggregation: form.aggregation,
      recipients: form.recipients,
      channels: form.channels,
      groups: form.groups,
      schedule: cleanSchedule(form.schedule),
      once: form.once,
      attachments: form.attachments,
      summary: form.summary.trim() || null,
      cooldownMinutes: form.cooldownMinutes,
      enabled: form.enabled,
    };

    const done = {
      onSuccess: () => {
        toast.success(t('alerts.saved'));
        setEditing(null);
      },
      onError: (error: unknown) => {
        toast.error(refusedRecipients(error, t) ?? errorText(error, t('errors.saveFailed')));
      },
    };

    if (editing === 'new') {
      createMutation.mutate(payload, done);
    } else if (editing !== null) {
      updateMutation.mutate({ ulid: editing, payload }, done);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={onCloseAutoFocus}
        className="flex max-h-[90vh] max-w-2xl flex-col overflow-hidden"
      >
        <DialogHeader>
          <DialogTitle>{t('alerts.title')}</DialogTitle>
          <DialogDescription>
            {widgetName
              ? t('alerts.descriptionFor', { widget: widgetName })
              : t('alerts.description')}
          </DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
          <p className="text-sm text-muted-foreground">{t('executionAccess')}</p>
          {listQuery.isPending && <Skeleton className="h-20" />}
          {listQuery.isError && (
            <p className="text-xs text-destructive">{t('errors.loadFailed')}</p>
          )}

          {listQuery.isSuccess && alerts.length === 0 && editing === null && (
            <p className="py-4 text-center text-xs text-muted-foreground">{t('alerts.empty')}</p>
          )}

          {alerts.length > 0 && (
            <ul className="space-y-1.5">
              {alerts.map((alert) => (
                <li
                  key={alert.ulid}
                  className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-2 rounded-md border p-2 sm:grid-cols-[auto_minmax(0,1fr)_auto]"
                >
                  <BellRing className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                  <div className="min-w-0 flex-1">
                    {alert.needsAccessReview && (
                      <p className="mb-1 text-xs text-amber-700 dark:text-amber-400">
                        {t('executionReview')}
                      </p>
                    )}
                    <p className="truncate font-mono text-xs font-medium">
                      {conditionLabel(alert)}
                    </p>
                    <p className="break-words text-[10px] text-muted-foreground">
                      {[
                        alert.customer?.name ?? '',
                        alert.recipients.join(', '),
                        alert.channels.length > 0
                          ? t('channels:picker.count', { count: alert.channels.length })
                          : '',
                        alert.groups.length > 0
                          ? t('groups.count', { count: alert.groups.length })
                          : '',
                        alert.attachments.map((format) => format.toUpperCase()).join(' + '),
                        scheduleLabel(alert.schedule, t),
                        alert.once ? t('alerts.once') : '',
                        t('alerts.cooldownSummary', { minutes: alert.cooldownMinutes }),
                      ]
                        .filter((part) => part !== '')
                        .join(' · ')}
                    </p>
                    <p className="text-[10px] text-muted-foreground">
                      {t('alerts.lastTriggered', { date: fmt(alert.lastTriggeredAt) })} ·{' '}
                      {t('alerts.lastValue', {
                        value:
                          alert.lastValue === null
                            ? '—'
                            : `${alert.lastValue}${unit(alert.aggregation)}`,
                      })}
                    </p>
                    <AlertEvaluationStatus evaluation={alert.evaluation} />
                  </div>
                  <div className="col-start-2 flex items-center gap-2 sm:col-start-auto">
                    <Switch
                      aria-label={t('alerts.toggle', { condition: conditionLabel(alert) })}
                      checked={alert.enabled}
                      onCheckedChange={(checked) =>
                        updateMutation.mutate({ ulid: alert.ulid, payload: { enabled: checked } })
                      }
                    />
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('alerts.edit', { condition: conditionLabel(alert) })}
                      onClick={() => openForm(alert)}
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('alerts.delete', { condition: conditionLabel(alert) })}
                      onClick={() =>
                        deleteMutation.mutate(alert.ulid, {
                          onSuccess: () => toast.success(t('alerts.deleted')),
                        })
                      }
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
              <Plus className="h-3.5 w-3.5" /> {t('alerts.new')}
            </Button>
          ) : (
            <div className="space-y-3 rounded-md border p-3">
              <div className="flex items-center justify-between">
                <p className="text-xs font-semibold">
                  {editing === 'new' ? t('alerts.new') : t('alerts.editTitle')}
                </p>
                <button
                  type="button"
                  aria-label={t('alerts.closeForm')}
                  onClick={() => setEditing(null)}
                >
                  <X className="h-3.5 w-3.5 text-muted-foreground" />
                </button>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                {!isRows && !isGoal && (
                  <div className="space-y-1">
                    <Label htmlFor="alert-metric" className="text-xs">
                      {t(isDataAge ? 'alerts.dateMetricLabel' : 'alerts.metricLabel')}
                    </Label>
                    {metrics.length > 0 ? (
                      <select
                        id="alert-metric"
                        className={`${inputCls} w-full`}
                        value={metricPath}
                        onChange={(e) => setForm((f) => ({ ...f, metricPath: e.target.value }))}
                      >
                        {!metrics.includes(metricPath) && (
                          <option value={metricPath}>{metricPath}</option>
                        )}
                        {metrics.map((column) => (
                          <option key={column} value={column}>
                            {column}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <Input
                        id="alert-metric"
                        className="h-8 font-mono text-xs"
                        placeholder={t('alerts.metricPlaceholder')}
                        value={metricPath}
                        onChange={(e) => setForm((f) => ({ ...f, metricPath: e.target.value }))}
                      />
                    )}
                    <p className="text-[10px] text-muted-foreground">
                      {t(isDataAge ? 'alerts.ageHint' : 'alerts.metricHint')}
                    </p>
                    {metricsQuery.isFetching && (
                      <p role="status" className="text-xs text-muted-foreground">
                        {t('alerts.loadingMetrics')}
                      </p>
                    )}
                    {metricsQuery.isError && (
                      <p role="alert" className="text-xs text-destructive">
                        {t('alerts.metricsFailed')}
                      </p>
                    )}
                    {metricsQuery.isSuccess && metrics.length === 0 && (
                      <p className="text-xs text-muted-foreground">
                        {t(isDataAge ? 'alerts.noDateMetrics' : 'alerts.noMetrics')}
                      </p>
                    )}
                    {metrics.length > 0 && !metrics.includes(metricPath) && (
                      <p className="text-xs text-amber-700 dark:text-amber-400">
                        {t(isDataAge ? 'alerts.noDateMetrics' : 'alerts.missingMetric')}
                      </p>
                    )}
                  </div>
                )}

                {perCustomer && (
                  <div className="col-span-full">
                    <ReaderChoice
                      id="alert-customer"
                      value={form.customer}
                      none={t('customers:reader.base')}
                      label={t('customers:reader.for')}
                      hint={t(
                        form.customer ? 'customers:reader.sendHint' : 'customers:reader.baseHint',
                      )}
                      onChange={(customer) => setForm((f) => ({ ...f, customer }))}
                    />
                  </div>
                )}

                <div className="space-y-1">
                  <Label htmlFor="alert-aggregation" className="text-xs">
                    {t('alerts.aggregationLabel')}
                  </Label>
                  <select
                    id="alert-aggregation"
                    className={`${inputCls} w-full`}
                    value={form.aggregation}
                    onChange={(e) =>
                      setForm((f) => {
                        const aggregation = e.target.value as AlertAggregation;
                        const usual = {
                          age_hours: '24',
                          rows: '0',
                          goal: '0',
                          of_goal: '100',
                        } as Record<string, string>;
                        const changesKind =
                          f.aggregation !== aggregation &&
                          (f.aggregation in usual || aggregation in usual);
                        return {
                          ...f,
                          aggregation,
                          ...(changesKind
                            ? {
                                metricPath: '',
                                threshold: usual[aggregation] ?? '',
                                operator:
                                  aggregation === 'goal'
                                    ? ('eq' as const)
                                    : aggregation === 'of_goal'
                                      ? ('lt' as const)
                                      : ('gt' as const),
                              }
                            : {}),
                        };
                      })
                    }
                  >
                    {ALERT_AGGREGATIONS.map((aggregation) => (
                      <option key={aggregation} value={aggregation}>
                        {t(`aggregation.${aggregation}`)}
                      </option>
                    ))}
                  </select>
                </div>

                {isDataAge && (
                  <div className="col-span-full space-y-2 rounded-md border bg-muted/40 p-3">
                    <p role="note" className="text-xs text-muted-foreground">
                      {t('alerts.ageRequirements')}
                    </p>
                    <div className="flex flex-wrap gap-2">
                      {[24, 48, 168].map((hours) => (
                        <Button
                          key={hours}
                          type="button"
                          variant="outline"
                          size="sm"
                          onClick={() =>
                            setForm((f) => ({ ...f, operator: 'gt', threshold: String(hours) }))
                          }
                        >
                          {t('alerts.agePreset', { hours })}
                        </Button>
                      ))}
                    </div>
                  </div>
                )}
                {isRows && (
                  <p role="note" className="col-span-full text-xs text-muted-foreground">
                    {t('alerts.rowsHint')}
                  </p>
                )}
                {isGoal && (
                  <p role="note" className="col-span-full text-xs text-muted-foreground">
                    {t('alerts.goalHint')}
                  </p>
                )}
                {form.aggregation === 'of_goal' && (
                  <p role="note" className="col-span-full text-xs text-muted-foreground">
                    {t('alerts.ofGoalHint')}
                  </p>
                )}
                {form.aggregation === 'percent_change' && (
                  <div className="col-span-full space-y-2 rounded-md border bg-muted/40 p-3">
                    <p role="note" className="text-xs text-muted-foreground">
                      {t('alerts.percentHint')}
                    </p>
                    <details className="text-xs text-muted-foreground">
                      <summary className="cursor-pointer rounded font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
                        {t('alerts.percentDetails')}
                      </summary>
                      <p className="mt-2">{t('alerts.percentRequirements')}</p>
                    </details>
                    <div className="flex flex-wrap gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => setForm((f) => ({ ...f, operator: 'lt', threshold: '-10' }))}
                      >
                        {t('alerts.dropPreset')}
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => setForm((f) => ({ ...f, operator: 'gt', threshold: '10' }))}
                      >
                        {t('alerts.risePreset')}
                      </Button>
                    </div>
                  </div>
                )}
                {!isGoal && (
                  <>
                    <div className="space-y-1">
                      <Label htmlFor="alert-operator" className="text-xs">
                        {t('alerts.operatorLabel')}
                      </Label>
                      <select
                        id="alert-operator"
                        className={`${inputCls} w-full`}
                        value={form.operator}
                        onChange={(e) =>
                          setForm((f) => ({ ...f, operator: e.target.value as AlertOperator }))
                        }
                      >
                        {ALERT_OPERATORS.map((operator) => (
                          <option key={operator} value={operator}>
                            {OPERATOR_SYMBOLS[operator]} {t(`operator.${operator}`)}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="alert-threshold" className="text-xs">
                        {t(
                          isDataAge
                            ? 'alerts.ageThreshold'
                            : form.aggregation === 'percent_change'
                              ? 'alerts.percentThreshold'
                              : form.aggregation === 'of_goal'
                                ? 'alerts.ofGoalThreshold'
                                : 'alerts.thresholdLabel',
                        )}
                      </Label>
                      <Input
                        id="alert-threshold"
                        type="number"
                        min={isDataAge || isRows ? 0 : undefined}
                        step="any"
                        className="h-8 text-xs"
                        value={form.threshold}
                        onChange={(e) => setForm((f) => ({ ...f, threshold: e.target.value }))}
                      />
                    </div>
                  </>
                )}

                <div className="space-y-1">
                  <Label htmlFor="alert-cooldown" className="text-xs">
                    {t('alerts.cooldownLabel')}
                  </Label>
                  <Input
                    id="alert-cooldown"
                    type="number"
                    min={0}
                    className="h-8 text-xs"
                    value={form.cooldownMinutes}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, cooldownMinutes: Number(e.target.value) }))
                    }
                  />
                  <p className="text-[10px] text-muted-foreground">{t('alerts.cooldownHint')}</p>
                </div>
              </div>

              <section
                aria-label={t('alerts.previewTitle')}
                className="space-y-2 rounded-md border bg-muted/40 p-3"
              >
                <p className="text-xs text-muted-foreground">{t('alerts.previewScope')}</p>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={!conditionValid || previewMutation.isPending || metricsQuery.isFetching}
                  onClick={() => previewMutation.mutate(condition)}
                >
                  {previewMutation.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  {t(previewMutation.isPending ? 'alerts.previewRunning' : 'alerts.previewAction')}
                </Button>
                {previewMutation.isError && previewMatches && (
                  <p role="alert" className="text-xs text-destructive">
                    {t('alerts.previewFailed')}
                  </p>
                )}
                {preview && (
                  <div role="status" className="space-y-1 text-xs">
                    {preview.goal && preview.value !== undefined && (
                      <GoalPreview value={preview.value} standing={preview.goal} />
                    )}
                    {preview.status === 'ready' && preview.value !== undefined && !preview.goal && (
                      <>
                        <p className="font-medium">
                          {t(
                            preview.conditionMet ? 'alerts.conditionMet' : 'alerts.conditionNotMet',
                          )}
                        </p>
                        <p className="font-mono">
                          {number(preview.value)}
                          {unit(form.aggregation)} {OPERATOR_SYMBOLS[form.operator]}{' '}
                          {number(condition.threshold)}
                          {unit(form.aggregation)}
                        </p>
                        {preview.freshness && (
                          <p>{t('alerts.latestDate', { date: fmt(preview.freshness.latestAt) })}</p>
                        )}
                        {preview.comparison && (
                          <p>
                            {preview.comparison.from}: {number(preview.comparison.previous)} →{' '}
                            {preview.comparison.to}: {number(preview.comparison.current)}
                          </p>
                        )}
                      </>
                    )}
                    {preview.status === 'unavailable' && (
                      <>
                        <p className="font-medium">{t('alerts.previewUnavailable')}</p>
                        <p>
                          {t(
                            preview.reason === 'data_age_future'
                              ? 'alerts.ageFuture'
                              : preview.reason === 'goal_unavailable'
                                ? 'alerts.goalUnavailable'
                                : preview.reason === 'data_age_truncated'
                                  ? 'alerts.ageTruncated'
                                  : preview.reason === 'data_age_unavailable'
                                    ? 'alerts.ageRequirements'
                                    : preview.reason === 'percent_change_unavailable'
                                      ? 'alerts.percentRequirements'
                                      : preview.reason === 'numeric_unavailable'
                                        ? 'alerts.previewNumeric'
                                        : preview.reason === 'result_truncated'
                                          ? 'alerts.resultTruncated'
                                          : preview.reason === 'sum_unavailable'
                                            ? 'alerts.sumUnavailable'
                                            : 'alerts.missingMetric',
                          )}
                        </p>
                      </>
                    )}
                    <p className="text-muted-foreground">
                      {t('alerts.previewAt', { date: fmt(preview.evaluatedAt) })}
                    </p>
                    {preview.materializedAt && (
                      <p className="text-muted-foreground">
                        {t('alerts.previewCopy', { date: fmt(preview.materializedAt) })}
                      </p>
                    )}
                    {preview.truncated && (
                      <p className="text-amber-700 dark:text-amber-400">
                        {t('alerts.previewTruncated')}
                      </p>
                    )}
                  </div>
                )}
              </section>

              <ScheduleFields
                idPrefix="alert"
                kinds={ALERT_SCHEDULES}
                value={form.schedule}
                onChange={(change) =>
                  setForm((f) => ({ ...f, schedule: { ...f.schedule, ...change } }))
                }
              />

              <RecipientsInput
                idPrefix="alert"
                max={MAX_RECIPIENTS}
                value={form.recipients}
                onChange={(recipients) => setForm((f) => ({ ...f, recipients }))}
              />

              <GroupPicker
                idPrefix="alert"
                value={form.groups}
                onChange={(groups) => setForm((f) => ({ ...f, groups }))}
              />

              <ChannelPicker
                idPrefix="alert"
                value={form.channels}
                onChange={(channels) => setForm((f) => ({ ...f, channels }))}
              />

              <AttachmentPicker
                idPrefix="alert"
                formats={TABLE_FORMATS}
                value={form.attachments}
                onChange={(attachments) => setForm((f) => ({ ...f, attachments }))}
              />

              <SummaryField
                idPrefix="alert"
                value={form.summary}
                onChange={(summary) => setForm((f) => ({ ...f, summary }))}
                blocked={conditionValid ? undefined : t('summary.needsCondition')}
                preview={async (summary) =>
                  (await alertsApi.preview(widgetUlid, { ...condition, summary })).summary
                }
              />

              <label className="flex items-start gap-2 text-xs">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={form.once}
                  onChange={(e) => setForm((f) => ({ ...f, once: e.target.checked }))}
                />
                <span>
                  {t('alerts.onceLabel')}
                  <span className="mt-0.5 block text-[11px] text-muted-foreground">
                    {t('alerts.onceHint')}
                  </span>
                </span>
              </label>

              <label className="flex items-center gap-2 text-xs">
                <Switch
                  aria-label={t('alerts.enabledLabel')}
                  checked={form.enabled}
                  onCheckedChange={(checked) => setForm((f) => ({ ...f, enabled: checked }))}
                />
                {t('alerts.enabledLabel')}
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
