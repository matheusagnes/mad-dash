/**
 * Models › Pré-agregações — store one small aggregate of this model and let
 * the query router answer from it instead of from the fact rows.
 *
 * The screen has three jobs, in this order:
 *
 *   SUGGEST   the server already knows what the dashboards ask ("3 widgets
 *             consultam Receita por mês e País"), so the first thing an editor
 *             sees is the pre-aggregation worth having — one click, never
 *             created behind their back.
 *   EXPLAIN   what each rollup stores, in words, and exactly which questions
 *             it can answer (a monthly rollup answers month, quarter and year
 *             — never day).
 *   BE HONEST the same freshness contract materialization signed: "dados de
 *             HH:MM", a visible stale state, and a failed refresh shown next
 *             to the numbers it did not replace.
 */
import {
  AlertTriangle,
  CircleHelp,
  Clock,
  Layers,
  Loader2,
  Plus,
  RefreshCw,
  Trash2,
  Wand2,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  MATERIALIZATION_SCHEDULE_KINDS,
  type MaterializationSchedule,
  type MaterializationScheduleKind,
} from '../materialization';
import { useDataset } from '../queries';
import {
  DEFAULT_ROLLUP_SCHEDULE,
  ROLLUP_COARSENING,
  ROLLUP_GRAINS,
  emptyRollupDefinition,
  useCreateRollup,
  useDeleteRollup,
  useRefreshRollup,
  useRollups,
  useUpdateRollup,
  type Rollup,
  type RollupDefinition,
  type RollupGrain,
  type RollupSuggestion,
} from '../rollups';
import { isCalculatedMetric, type Dataset, type MetricAgg } from '../types';

const selectCls =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];
/** A shorter month uses its last day. */
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);

/** Aggregations a rollup cannot store; the picker says why rather than hiding them. */
const UNSUPPORTED_AGGS: MetricAgg[] = [
  'countDistinct',
  'median',
  'percentile',
  'stddev',
  'variance',
];

interface Props {
  /** Empty while the model has not been saved yet. */
  datasetUlid: string;
}

export function RollupPanel({ datasetUlid }: Props) {
  const { t } = useTranslation('rollups');
  const query = useRollups(datasetUlid);
  const datasetQuery = useDataset(datasetUlid === '' ? undefined : datasetUlid);
  const [editing, setEditing] = useState<{
    rollup: Rollup | null;
    definition: RollupDefinition;
  } | null>(null);

  if (datasetUlid === '') {
    return null;
  }

  const dataset = datasetQuery.data;
  if (query.isFetching && editing === null) {
    return <Skeleton className="h-24 w-full" />;
  }
  const restricted = query.data?.detailsRestricted === true;
  if (restricted) {
    return (
      <section className="space-y-2 rounded-lg border border-border p-4">
        <h2 className="text-sm font-semibold">{t('title')}</h2>
        <p role="status" className="text-sm text-muted-foreground">
          {t('restricted')}
        </p>
      </section>
    );
  }

  return (
    <section className="flex flex-col gap-4 rounded-lg border border-border p-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
            <Layers className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
            {t('title')}
          </h2>
          <p className="text-xs text-muted-foreground">{t('subtitle')}</p>
        </div>

        <Button
          size="sm"
          variant="outline"
          disabled={dataset === undefined || editing !== null}
          onClick={() => setEditing({ rollup: null, definition: emptyRollupDefinition() })}
        >
          <Plus className="h-4 w-4" aria-hidden="true" />
          {t('new')}
        </Button>
      </header>

      {query.isPending || dataset === undefined ? (
        <Skeleton className="h-24 w-full" />
      ) : query.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {t('loadFailed')}
        </p>
      ) : (
        <>
          {editing !== null && (
            <RollupForm
              datasetUlid={datasetUlid}
              dataset={dataset}
              rollup={editing.rollup}
              initial={editing.definition}
              onDone={() => setEditing(null)}
            />
          )}

          {query.data.suggestions.length > 0 && editing === null && (
            <ul className="flex flex-col gap-2">
              {query.data.suggestions.map((suggestion, index) => (
                <SuggestionCard
                  key={index}
                  suggestion={suggestion}
                  onAccept={() => setEditing({ rollup: null, definition: suggestion.definition })}
                />
              ))}
            </ul>
          )}

          {query.data.rollups.length === 0 ? (
            <p className="rounded-md border border-dashed border-border px-3 py-6 text-center text-xs text-muted-foreground">
              {t('empty')}
            </p>
          ) : (
            <ul className="flex flex-col gap-2">
              {query.data.rollups.map((rollup) => (
                <RollupRow
                  key={rollup.ulid}
                  datasetUlid={datasetUlid}
                  dataset={dataset}
                  rollup={rollup}
                  onEdit={() => setEditing({ rollup, definition: rollup.definition })}
                />
              ))}
            </ul>
          )}

          <ul className="flex list-disc flex-col gap-1 pl-4 text-xs text-muted-foreground">
            <li>{t('notes.matching')}</li>
            <li>{t('notes.grain')}</li>
            <li>{t('notes.refused')}</li>
          </ul>
        </>
      )}
    </section>
  );
}

/**
 * "3 widgets consultam Receita por mês e País." The sentence is assembled
 * here, in the reader's language, from the labels the server sent — accepting
 * it only OPENS the form, pre-filled: nothing is created until someone saves.
 */
function SuggestionCard({
  suggestion,
  onAccept,
}: {
  suggestion: RollupSuggestion;
  onAccept: () => void;
}) {
  const { t } = useTranslation('rollups');

  const by = [
    ...(suggestion.timeLabel !== null
      ? [`${suggestion.timeLabel} (${t(`grains.${suggestion.grain ?? 'month'}`)})`]
      : []),
    ...suggestion.dimensionLabels,
  ].join(', ');

  return (
    <li className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[var(--info,theme(colors.border))] bg-secondary/40 px-3 py-2">
      <p className="flex items-start gap-2 text-xs text-foreground">
        <Wand2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span>
          {t('suggestion.sentence', {
            count: suggestion.widgetCount,
            metrics: suggestion.metricLabels.join(', '),
            dimensions: by,
          })}
        </span>
      </p>
      <Button size="sm" onClick={onAccept}>
        {t('suggestion.accept')}
      </Button>
    </li>
  );
}

/** One stored pre-aggregation: what it holds, how fresh it is, what to do. */
function RollupRow({
  datasetUlid,
  dataset,
  rollup,
  onEdit,
}: {
  datasetUlid: string;
  dataset: Dataset;
  rollup: Rollup;
  onEdit: () => void;
}) {
  const { t, i18n } = useTranslation('rollups');
  const { t: tErrors } = useTranslation('errors');
  const refresh = useRefreshRollup(datasetUlid);
  const remove = useDeleteRollup(datasetUlid);

  const label = (name: string): string =>
    dataset.definition.fields.find((f) => f.name === name)?.label ?? name;
  const metricLabel = (name: string): string =>
    dataset.definition.metrics.find((m) => m.name === name)?.label ?? name;

  const failure = (error: unknown) =>
    toast.error(
      tErrors(error instanceof ApiError ? errorKey(error) : 'http.unexpected', {
        defaultValue: tErrors('http.unexpected'),
      }),
    );

  const dimensions = [
    ...(rollup.definition.timeDimension !== null
      ? [
          `${label(rollup.definition.timeDimension.field)} (${t(
            `grains.${rollup.definition.timeDimension.grain}`,
          )})`,
        ]
      : []),
    ...rollup.definition.dimensions.map(label),
  ];

  return (
    <li className="flex flex-col gap-2 rounded-md border border-border px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-col">
          <span className="truncate text-sm font-medium text-foreground">{rollup.name}</span>
          <span className="truncate text-xs text-muted-foreground">
            {t('summary', {
              metrics: rollup.definition.metrics.map(metricLabel).join(', '),
              dimensions: dimensions.join(', '),
            })}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <RollupBadge rollup={rollup} />
          <Button
            size="sm"
            variant="outline"
            disabled={refresh.isPending}
            onClick={() =>
              refresh.mutate(rollup.ulid, {
                onSuccess: (next) => toast.success(t('refreshed', { count: next.rowCount ?? 0 })),
                onError: failure,
              })
            }
          >
            {refresh.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            ) : (
              <RefreshCw className="h-4 w-4" aria-hidden="true" />
            )}
            {t('refreshNow')}
          </Button>
          <Button size="sm" variant="outline" onClick={onEdit}>
            {t('edit')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            aria-label={t('delete')}
            disabled={remove.isPending}
            onClick={() => {
              if (!window.confirm(t('deleteConfirm', { name: rollup.name }))) return;
              remove.mutate(rollup.ulid, {
                onSuccess: () => toast.success(t('deleted')),
                onError: failure,
              });
            }}
          >
            <Trash2 className="h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
      </div>

      <p className="text-xs text-muted-foreground">
        {rollup.lastRunAt === null
          ? t('neverRun')
          : t('lastRun', {
              count: rollup.rowCount ?? 0,
              at: new Date(rollup.lastRunAt).toLocaleString(i18n.language),
            })}
      </p>

      <RollupVerdict rollup={rollup} />

      {rollup.status === 'error' && rollup.error !== null && (
        <p
          role="alert"
          className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/5 px-2 py-1 text-xs text-destructive"
        >
          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>
            {t('failed')} <span className="font-mono">{rollup.error}</span>
          </span>
        </p>
      )}
    </li>
  );
}

/**
 * "Não usada pelas consultas atuais porque…"
 *
 * The matcher has always known exactly why it refused; until now nothing said
 * it out loud, so an author whose chart still scanned the fact table had to
 * guess. The reason string comes straight from the server's vocabulary and is
 * translated by key — an unknown one (an older client against a newer server)
 * falls back to the generic sentence rather than printing `bucket_not_derivable`
 * at a human.
 *
 * Nothing is shown while the rollup answers something, or while the model has
 * no queries at all: silence is correct there, and a badge saying "tudo certo"
 * on every row would be noise.
 */
function RollupVerdict({ rollup }: { rollup: Rollup }) {
  const { t } = useTranslation('rollups');
  const usage = rollup.usage;

  if (usage === undefined || usage === null) return null;

  if (usage.matches > 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('verdict.answering', { count: usage.matches })}
      </p>
    );
  }

  if (usage.reason === null) return null;

  return (
    <p className="border-[var(--warn)]/40 bg-[var(--warn)]/5 flex items-start gap-2 rounded-md border px-2 py-1 text-xs text-muted-foreground">
      <CircleHelp className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--warn)]" aria-hidden="true" />
      <span>
        {t('verdict.unused')} {t(`reasons.${usage.reason}`, { defaultValue: t('reasons.unknown') })}
      </span>
    </p>
  );
}

/**
 * Three states, never conflated: never built (nothing is being answered from
 * it), fresh (the badge names the instant the numbers were computed) and stale
 * (numbers exist but the router has stopped using them).
 */
function RollupBadge({ rollup }: { rollup: Rollup }) {
  const { t, i18n } = useTranslation('rollups');

  if (rollup.lastRunAt === null) {
    return <Badge variant="outline">{t('badge.never')}</Badge>;
  }

  const at = new Date(rollup.lastRunAt).toLocaleTimeString(i18n.language, {
    hour: '2-digit',
    minute: '2-digit',
  });

  return (
    <span
      role="status"
      className={
        'flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs ' +
        (rollup.fresh
          ? 'border-border text-muted-foreground'
          : 'border-[var(--warn)] text-[var(--warn)]')
      }
    >
      <Clock className="h-3 w-3" aria-hidden="true" />
      {rollup.fresh ? t('badge.at', { at }) : t('badge.stale', { at })}
    </span>
  );
}

/** Create / edit: what to store, and when to rebuild it. */
function RollupForm({
  datasetUlid,
  dataset,
  rollup,
  initial,
  onDone,
}: {
  datasetUlid: string;
  dataset: Dataset;
  rollup: Rollup | null;
  initial: RollupDefinition;
  onDone: () => void;
}) {
  const { t } = useTranslation('rollups');
  const { t: tErrors } = useTranslation('errors');
  const create = useCreateRollup(datasetUlid);
  const update = useUpdateRollup(datasetUlid);

  const [name, setName] = useState(rollup?.name ?? '');
  const [definition, setDefinition] = useState<RollupDefinition>(initial);
  const [schedule, setSchedule] = useState<MaterializationSchedule>(
    rollup?.schedule ?? DEFAULT_ROLLUP_SCHEDULE,
  );

  const dateFields = dataset.definition.fields.filter(
    (field) => field.type === 'date' || field.type === 'datetime',
  );
  const pending = create.isPending || update.isPending;

  const toggle = (list: string[], value: string): string[] =>
    list.includes(value) ? list.filter((entry) => entry !== value) : [...list, value];

  const save = () => {
    const payload = {
      name: name.trim(),
      definition,
      schedule: {
        ...schedule,
        weekday: schedule.kind === 'weekly' ? (schedule.weekday ?? 1) : null,
        monthday: schedule.kind === 'monthly' ? (schedule.monthday ?? 1) : null,
      },
    };

    const onError = (error: unknown) =>
      toast.error(
        error instanceof ApiError && typeof error.message === 'string' && error.message !== ''
          ? error.message
          : tErrors('http.unexpected'),
      );

    if (rollup === null) {
      create.mutate(payload, {
        onSuccess: () => {
          toast.success(t('saved'));
          onDone();
        },
        onError,
      });

      return;
    }

    update.mutate(
      { rollup: rollup.ulid, payload },
      {
        onSuccess: () => {
          toast.success(t('saved'));
          onDone();
        },
        onError,
      },
    );
  };

  return (
    <div className="flex flex-col gap-4 rounded-lg border border-border bg-secondary/20 p-3">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="rollup-name">{t('form.name')}</Label>
        <Input
          id="rollup-name"
          value={name}
          placeholder={t('form.namePlaceholder')}
          onChange={(event) => setName(event.target.value)}
        />
      </div>

      <fieldset className="flex flex-col gap-2">
        <legend className="text-xs font-medium text-foreground">{t('form.metrics')}</legend>
        <p className="text-xs text-muted-foreground">{t('form.metricsHelp')}</p>
        <div className="grid gap-1.5 sm:grid-cols-2">
          {dataset.definition.metrics.map((metric) => {
            const unsupported =
              !isCalculatedMetric(metric) && UNSUPPORTED_AGGS.includes(metric.agg);

            return (
              <label
                key={metric.name}
                className={
                  'flex items-center gap-2 text-xs ' +
                  (unsupported ? 'text-muted-foreground' : 'text-foreground')
                }
              >
                <Checkbox
                  checked={definition.metrics.includes(metric.name)}
                  disabled={unsupported}
                  aria-label={metric.label}
                  onCheckedChange={() =>
                    setDefinition((current) => ({
                      ...current,
                      metrics: toggle(current.metrics, metric.name),
                    }))
                  }
                />
                <span className="truncate">
                  {metric.label}
                  {unsupported && ` — ${t('form.metricUnsupported')}`}
                </span>
              </label>
            );
          })}
        </div>
      </fieldset>

      <fieldset className="flex flex-col gap-2">
        <legend className="text-xs font-medium text-foreground">{t('form.dimensions')}</legend>
        <p className="text-xs text-muted-foreground">{t('form.dimensionsHelp')}</p>
        <div className="grid gap-1.5 sm:grid-cols-2">
          {dataset.definition.fields
            .filter((field) => field.name !== definition.timeDimension?.field)
            .map((field) => (
              <label key={field.name} className="flex items-center gap-2 text-xs text-foreground">
                <Checkbox
                  checked={definition.dimensions.includes(field.name)}
                  aria-label={field.label}
                  onCheckedChange={() =>
                    setDefinition((current) => ({
                      ...current,
                      dimensions: toggle(current.dimensions, field.name),
                    }))
                  }
                />
                <span className="truncate">{field.label}</span>
              </label>
            ))}
        </div>
      </fieldset>

      <fieldset className="grid gap-3 sm:grid-cols-2">
        <legend className="text-xs font-medium text-foreground">{t('form.time')}</legend>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="rollup-time-field">{t('form.timeField')}</Label>
          <select
            id="rollup-time-field"
            className={selectCls}
            value={definition.timeDimension?.field ?? ''}
            onChange={(event) =>
              setDefinition((current) => ({
                ...current,
                timeDimension:
                  event.target.value === ''
                    ? null
                    : {
                        field: event.target.value,
                        grain: current.timeDimension?.grain ?? 'month',
                      },
                dimensions: current.dimensions.filter((name) => name !== event.target.value),
              }))
            }
          >
            <option value="">{t('form.timeNone')}</option>
            {dateFields.map((field) => (
              <option key={field.name} value={field.name}>
                {field.label}
              </option>
            ))}
          </select>
        </div>

        {definition.timeDimension !== null && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="rollup-grain">{t('form.grain')}</Label>
            <select
              id="rollup-grain"
              className={selectCls}
              value={definition.timeDimension.grain}
              onChange={(event) =>
                setDefinition((current) => ({
                  ...current,
                  timeDimension:
                    current.timeDimension === null
                      ? null
                      : { ...current.timeDimension, grain: event.target.value as RollupGrain },
                }))
              }
            >
              {ROLLUP_GRAINS.map((grain) => (
                <option key={grain} value={grain}>
                  {t(`grains.${grain}`)}
                </option>
              ))}
            </select>
            <p className="text-xs text-muted-foreground">
              {t('form.grainHelp', {
                grains: ROLLUP_COARSENING[definition.timeDimension.grain]
                  .map((grain) => t(`grains.${grain}`))
                  .join(', '),
              })}
            </p>
          </div>
        )}
      </fieldset>

      <fieldset className="grid gap-3 sm:grid-cols-2">
        <legend className="text-xs font-medium text-foreground">{t('form.schedule')}</legend>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="rollup-kind">{t('form.scheduleKind')}</Label>
          <select
            id="rollup-kind"
            className={selectCls}
            value={schedule.kind}
            onChange={(event) =>
              setSchedule((current) => ({
                ...current,
                kind: event.target.value as MaterializationScheduleKind,
              }))
            }
          >
            {MATERIALIZATION_SCHEDULE_KINDS.map((kind) => (
              <option key={kind} value={kind}>
                {t(`schedule.${kind}`)}
              </option>
            ))}
          </select>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="rollup-hour">{t('form.scheduleHour')}</Label>
          <select
            id="rollup-hour"
            className={selectCls}
            value={String(schedule.hour)}
            onChange={(event) =>
              setSchedule((current) => ({ ...current, hour: Number(event.target.value) }))
            }
          >
            {HOURS.map((hour) => (
              <option key={hour} value={String(hour)}>
                {String(hour).padStart(2, '0')}:00
              </option>
            ))}
          </select>
        </div>

        {schedule.kind === 'weekly' && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="rollup-weekday">{t('form.scheduleWeekday')}</Label>
            <select
              id="rollup-weekday"
              className={selectCls}
              value={String(schedule.weekday ?? 1)}
              onChange={(event) =>
                setSchedule((current) => ({ ...current, weekday: Number(event.target.value) }))
              }
            >
              {WEEKDAYS.map((day) => (
                <option key={day} value={String(day)}>
                  {t(`weekdays.${day}`)}
                </option>
              ))}
            </select>
          </div>
        )}

        {schedule.kind === 'monthly' && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="rollup-monthday">{t('form.scheduleMonthday')}</Label>
            <select
              id="rollup-monthday"
              className={selectCls}
              value={String(schedule.monthday ?? 1)}
              onChange={(event) =>
                setSchedule((current) => ({ ...current, monthday: Number(event.target.value) }))
              }
            >
              {MONTH_DAYS.map((day) => (
                <option key={day} value={String(day)}>
                  {day}
                </option>
              ))}
            </select>
          </div>
        )}

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="rollup-timezone">{t('form.scheduleTimezone')}</Label>
          <Input
            id="rollup-timezone"
            className="font-mono"
            value={schedule.timezone}
            onChange={(event) =>
              setSchedule((current) => ({ ...current, timezone: event.target.value }))
            }
          />
        </div>
      </fieldset>

      <div className="flex flex-wrap items-center gap-2">
        <Button
          onClick={save}
          disabled={pending || name.trim() === '' || definition.metrics.length === 0}
        >
          {pending ? t('saving') : t('save')}
        </Button>
        <Button variant="outline" onClick={onDone} disabled={pending}>
          {t('cancel')}
        </Button>
        {rollup !== null && (
          <span className="text-xs text-muted-foreground">{t('form.rebuildNotice')}</span>
        )}
      </div>
    </div>
  );
}
