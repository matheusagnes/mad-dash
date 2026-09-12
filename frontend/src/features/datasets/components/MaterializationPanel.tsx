/**
 * Models › Materialização — persist this dataset into the managed store and
 * answer every query from it instead of from the source database.
 *
 * The screen's job is FRESHNESS HONESTY. A materialized dataset is a copy, so
 * the panel always answers three questions without being asked:
 *
 *   what is it doing   mode + cadence
 *   how old is it      "Dados de HH:MM" (and a stale badge past the limit)
 *   did it break       the last failure, verbatim, next to the data it did not
 *                      replace
 *
 * The refresh button runs the real thing inline and reports the row count.
 * Failures are shown, never swallowed: a dataset whose refresh has been
 * failing for a week is exactly the one whose numbers people are about to
 * quote in a meeting.
 */
import { AlertTriangle, Clock, Database, Loader2, RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  MATERIALIZATION_SCHEDULE_KINDS,
  useMaterialization,
  useRefreshMaterialization,
  useUpdateMaterialization,
  type MaterializationMode,
  type MaterializationSchedule,
  type MaterializationScheduleKind,
  type MaterializationState,
} from '../materialization';

const selectCls =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];
/** The server clamps above 28 — never offer a day February does not have. */
const MONTH_DAYS = Array.from({ length: 28 }, (_, i) => i + 1);

const DEFAULT_SCHEDULE: MaterializationSchedule = {
  kind: 'daily',
  hour: 5,
  weekday: null,
  monthday: null,
  timezone: 'America/Sao_Paulo',
};

interface Props {
  /** Empty while the model has not been saved yet. */
  datasetUlid: string;
}

export function MaterializationPanel({ datasetUlid }: Props) {
  const { t } = useTranslation('datasets');
  const query = useMaterialization(datasetUlid);
  const state = query.isSuccess && !query.isFetching ? query.data : undefined;

  if (datasetUlid === '') {
    return null;
  }

  return (
    <section className="flex flex-col gap-4 rounded-lg border border-border p-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
            <Database className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
            {t('materialization.title')}
          </h2>
          <p className="text-xs text-muted-foreground">{t('materialization.subtitle')}</p>
        </div>

        {state !== undefined && !state.detailsRestricted && <FreshnessBadge state={state} />}
      </header>

      {query.isPending || state === undefined ? (
        <Skeleton className="h-32 w-full" />
      ) : state.detailsRestricted ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('materialization.restricted')}
        </p>
      ) : (
        // Mounted only once the state has loaded, so the form seeds its local
        // state straight from it — no effect re-syncing behind the user.
        <MaterializationSettings datasetUlid={datasetUlid} state={state} />
      )}
    </section>
  );
}

/** The editable half: mode, cadence, and the two actions. */
function MaterializationSettings({
  datasetUlid,
  state,
}: {
  datasetUlid: string;
  state: MaterializationState;
}) {
  const { t } = useTranslation('datasets');
  const { t: tErrors } = useTranslation('errors');
  const update = useUpdateMaterialization(datasetUlid);
  const refresh = useRefreshMaterialization(datasetUlid);

  // Defensive: anything that is not the persisted mode reads as `off`.
  const [mode, setMode] = useState<MaterializationMode>(state.mode === 'table' ? 'table' : 'off');
  const [schedule, setSchedule] = useState<MaterializationSchedule>(
    state.schedule ?? DEFAULT_SCHEDULE,
  );

  const save = () =>
    update.mutate(mode === 'table' ? { mode, schedule: normalize(schedule) } : { mode }, {
      onSuccess: () => toast.success(t('materialization.saved')),
      onError: (failure: unknown) =>
        toast.error(
          tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
            defaultValue: tErrors('http.unexpected'),
          }),
        ),
    });

  const runRefresh = () =>
    refresh.mutate(undefined, {
      onSuccess: (next) =>
        toast.success(t('materialization.refreshed', { rows: next.lastRowCount ?? 0 })),
      onError: (failure: unknown) =>
        toast.error(
          tErrors(failure instanceof ApiError ? failure.code : 'http.unexpected', {
            defaultValue: tErrors('http.unexpected'),
          }),
        ),
    });

  return (
    <div className="flex flex-col gap-4">
      {state.status === 'error' && state.error !== null && (
        <p
          role="alert"
          className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive"
        >
          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>
            {t('materialization.failed')} <span className="font-mono">{state.error}</span>
          </span>
        </p>
      )}

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="mat-mode">{t('materialization.mode.label')}</Label>
        <select
          id="mat-mode"
          className={selectCls}
          value={mode}
          onChange={(event) => setMode(event.target.value as MaterializationMode)}
        >
          <option value="off">{t('materialization.mode.off')}</option>
          <option value="table">{t('materialization.mode.table')}</option>
        </select>
        <p className="text-xs text-muted-foreground">{t(`materialization.mode.${mode}Help`)}</p>
      </div>

      {mode === 'table' && (
        <fieldset className="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-2">
          <legend className="px-1 text-xs font-medium text-foreground">
            {t('materialization.schedule.legend')}
          </legend>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="mat-kind">{t('materialization.schedule.kind')}</Label>
            <select
              id="mat-kind"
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
                  {t(`materialization.schedule.kinds.${kind}`)}
                </option>
              ))}
            </select>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="mat-hour">{t('materialization.schedule.hour')}</Label>
            <select
              id="mat-hour"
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
              <Label htmlFor="mat-weekday">{t('materialization.schedule.weekday')}</Label>
              <select
                id="mat-weekday"
                className={selectCls}
                value={String(schedule.weekday ?? 1)}
                onChange={(event) =>
                  setSchedule((current) => ({
                    ...current,
                    weekday: Number(event.target.value),
                  }))
                }
              >
                {WEEKDAYS.map((day) => (
                  <option key={day} value={String(day)}>
                    {t(`materialization.schedule.weekdays.${day}`)}
                  </option>
                ))}
              </select>
            </div>
          )}

          {schedule.kind === 'monthly' && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="mat-monthday">{t('materialization.schedule.monthday')}</Label>
              <select
                id="mat-monthday"
                className={selectCls}
                value={String(schedule.monthday ?? 1)}
                onChange={(event) =>
                  setSchedule((current) => ({
                    ...current,
                    monthday: Number(event.target.value),
                  }))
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
            <Label htmlFor="mat-timezone">{t('materialization.schedule.timezone')}</Label>
            <Input
              id="mat-timezone"
              className="font-mono"
              value={schedule.timezone}
              onChange={(event) =>
                setSchedule((current) => ({ ...current, timezone: event.target.value }))
              }
            />
          </div>
        </fieldset>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <Button onClick={save} disabled={update.isPending}>
          {update.isPending ? t('materialization.saving') : t('materialization.save')}
        </Button>

        <Button
          variant="outline"
          onClick={runRefresh}
          disabled={refresh.isPending || state.mode !== 'table'}
        >
          {refresh.isPending ? (
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          ) : (
            <RefreshCw className="h-4 w-4" aria-hidden="true" />
          )}
          {refresh.isPending ? t('materialization.refreshing') : t('materialization.refreshNow')}
        </Button>

        {state.lastRowCount !== null && (
          <span className="text-xs text-muted-foreground">
            {t('materialization.rows', { rows: state.lastRowCount })}
          </span>
        )}
      </div>

      <ul className="flex list-disc flex-col gap-1 pl-4 text-xs text-muted-foreground">
        <li>{t('materialization.notes.routing')}</li>
        <li>{t('materialization.notes.fallback')}</li>
        <li>{t('materialization.notes.params')}</li>
      </ul>
    </div>
  );
}

/**
 * "Dados de HH:MM" — or the honest alternative.
 *
 * Three states, never conflated: OFF (queries hit the source, so no claim is
 * made), FRESH (the badge names the instant the copy was produced) and STALE
 * (a copy exists but the router has stopped using it — saying "Dados de …"
 * there would be a lie about where the numbers came from).
 */
export function FreshnessBadge({
  state,
}: {
  state: { mode: string; fresh: boolean; lastRunAt: string | null };
}) {
  const { t, i18n } = useTranslation('datasets');

  if (state.mode !== 'table' || state.lastRunAt === null) {
    return (
      <span className="rounded-full border border-border px-2 py-0.5 text-xs text-muted-foreground">
        {t('materialization.badge.live')}
      </span>
    );
  }

  const at = new Date(state.lastRunAt).toLocaleTimeString(i18n.language, {
    hour: '2-digit',
    minute: '2-digit',
  });

  return (
    <span
      role="status"
      className={
        'flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs ' +
        (state.fresh
          ? 'border-border text-muted-foreground'
          : 'border-[var(--warn)] text-[var(--warn)]')
      }
    >
      <Clock className="h-3 w-3" aria-hidden="true" />
      {state.fresh
        ? t('materialization.badge.at', { at })
        : t('materialization.badge.stale', { at })}
    </span>
  );
}

/** Drop the parts that do not belong to the kind — the server ignores them. */
function normalize(schedule: MaterializationSchedule): MaterializationSchedule {
  return {
    ...schedule,
    weekday: schedule.kind === 'weekly' ? (schedule.weekday ?? 1) : null,
    monthday: schedule.kind === 'monthly' ? (schedule.monthday ?? 1) : null,
  };
}
