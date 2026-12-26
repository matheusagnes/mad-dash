/**
 * The one cache-policy editor, reused at all three levels (organization, data
 * source, dashboard).
 *
 * Two things it must get right, because both are how caching turns into
 * support tickets:
 *
 *  1. INHERIT IS A REAL CHOICE, distinct from "off". A level that says nothing
 *     defers to the one above it; a level that says `off` actively refuses to
 *     cache. The mode picker offers both, and the copy says which is which.
 *  2. THE EFFECTIVE POLICY IS ALWAYS VISIBLE, with the level it came from. An
 *     editor looking at an empty form must be able to see "60s, herdada da
 *     organização" instead of guessing that empty means no caching.
 *
 * The form is local state seeded ONCE from the server value: callers mount it
 * only after the policy has loaded, so there is no effect re-syncing state
 * behind the user's cursor.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  CACHE_SCHEDULE_KINDS,
  type CacheMode,
  type CachePolicy,
  type CachePolicyPayload,
  type CacheSchedule,
  type CacheScheduleKind,
} from '../types';

/** Radix-free native selects: this form is dense and lives inside dialogs. */
const selectCls =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];
/** A shorter month uses its last day. */
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);

/** "Inherit" is not a server mode; it is the absence of a policy. */
const INHERIT = 'inherit';
type FormMode = CacheMode | typeof INHERIT;

const DEFAULT_SCHEDULE: CacheSchedule = {
  kind: 'daily',
  hour: 6,
  weekday: null,
  monthday: null,
  timezone: 'America/Sao_Paulo',
};

interface Props {
  /** This level's own policy, or null when it inherits. */
  policy: CachePolicy | null;
  /** What actually applies right now, carrying the level it came from. */
  effective: CachePolicy;
  onSave: (payload: CachePolicyPayload) => void;
  saving?: boolean;
  disabled?: boolean;
  error?: unknown;
  /** Rendered under the mode picker — level-specific context. */
  hint?: string;
}

export function CachePolicyForm({
  policy,
  effective,
  onSave,
  saving = false,
  disabled = false,
  error,
  hint,
}: Props) {
  const { t } = useTranslation('cache');
  const { t: tErrors } = useTranslation('errors');

  // Seeded ONCE from the server value. Callers mount this form only after the
  // policy has loaded and re-key it when the object identity changes, so there
  // is no effect here re-syncing state behind the user's cursor — a save
  // elsewhere can never wipe what is being typed.
  const [mode, setMode] = useState<FormMode>(policy?.mode ?? INHERIT);
  const [ttl, setTtl] = useState(String(policy?.ttlS ?? effective.ttlS));
  const [times, setTimes] = useState(String(policy?.times ?? 60));
  const [schedule, setSchedule] = useState<CacheSchedule>(policy?.schedule ?? DEFAULT_SCHEDULE);

  const submit = () => {
    if (mode === INHERIT) {
      onSave({ policy: null });
      return;
    }
    if (mode === 'off') {
      onSave({ policy: { mode: 'off' } });
      return;
    }

    if (mode === 'adaptive') {
      onSave({ policy: { mode, times: Math.max(1, Number.parseInt(times, 10) || 1) } });
      return;
    }

    const seconds = Math.max(0, Number.parseInt(ttl, 10) || 0);

    onSave({
      policy:
        mode === 'scheduled'
          ? { mode, ttlS: seconds, schedule: normalize(schedule) }
          : { mode, ttlS: seconds },
    });
  };

  const errorMessage = error
    ? error instanceof ApiError
      ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
      : tErrors('http.unexpected')
    : null;

  return (
    <div className="flex flex-col gap-4">
      <EffectiveBadge effective={effective} inherited={policy === null} />

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="cache-mode">{t('mode.label')}</Label>
        <select
          id="cache-mode"
          className={selectCls}
          value={mode}
          disabled={disabled}
          onChange={(event) => setMode(event.target.value as FormMode)}
        >
          <option value={INHERIT}>{t('mode.inherit')}</option>
          <option value="off">{t('mode.off')}</option>
          <option value="ttl">{t('mode.ttl')}</option>
          <option value="adaptive">{t('mode.adaptive')}</option>
          <option value="scheduled">{t('mode.scheduled')}</option>
        </select>
        <p className="text-xs text-muted-foreground">
          {mode === INHERIT ? t('mode.inheritHelp') : t(`mode.${mode}Help`)}
        </p>
        {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
      </div>

      {(mode === 'ttl' || mode === 'scheduled') && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="cache-ttl">
            {mode === 'scheduled' ? t('ttl.scheduledLabel') : t('ttl.label')}
          </Label>
          <Input
            id="cache-ttl"
            type="number"
            min={0}
            inputMode="numeric"
            className="w-40"
            value={ttl}
            disabled={disabled}
            onChange={(event) => setTtl(event.target.value)}
          />
          <p className="text-xs text-muted-foreground">
            {mode === 'scheduled' ? t('ttl.scheduledHelp') : t('ttl.help')}
          </p>
        </div>
      )}

      {mode === 'adaptive' && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="cache-times">{t('times.label')}</Label>
          <Input
            id="cache-times"
            type="number"
            min={1}
            max={10000}
            inputMode="numeric"
            className="w-40"
            value={times}
            disabled={disabled}
            onChange={(event) => setTimes(event.target.value)}
          />
          <p className="text-xs text-muted-foreground">
            {t('times.help', {
              count: Math.round(((Number.parseInt(times, 10) || 1) / 6) * 10) / 10,
            })}
          </p>
        </div>
      )}

      {mode === 'scheduled' && (
        <fieldset className="flex flex-col gap-3 rounded-lg border border-border p-3">
          <legend className="px-1 text-xs font-medium text-foreground">
            {t('schedule.legend')}
          </legend>

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cache-kind">{t('schedule.kind')}</Label>
              <select
                id="cache-kind"
                className={selectCls}
                value={schedule.kind}
                disabled={disabled}
                onChange={(event) =>
                  setSchedule((current) => ({
                    ...current,
                    kind: event.target.value as CacheScheduleKind,
                  }))
                }
              >
                {CACHE_SCHEDULE_KINDS.map((kind) => (
                  <option key={kind} value={kind}>
                    {t(`schedule.kinds.${kind}`)}
                  </option>
                ))}
              </select>
            </div>

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="cache-hour">{t('schedule.hour')}</Label>
              <select
                id="cache-hour"
                className={selectCls}
                value={String(schedule.hour)}
                disabled={disabled}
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
                <Label htmlFor="cache-weekday">{t('schedule.weekday')}</Label>
                <select
                  id="cache-weekday"
                  className={selectCls}
                  value={String(schedule.weekday ?? 1)}
                  disabled={disabled}
                  onChange={(event) =>
                    setSchedule((current) => ({ ...current, weekday: Number(event.target.value) }))
                  }
                >
                  {WEEKDAYS.map((day) => (
                    <option key={day} value={String(day)}>
                      {t(`schedule.weekdays.${day}`)}
                    </option>
                  ))}
                </select>
              </div>
            )}

            {schedule.kind === 'monthly' && (
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="cache-monthday">{t('schedule.monthday')}</Label>
                <select
                  id="cache-monthday"
                  className={selectCls}
                  value={String(schedule.monthday ?? 1)}
                  disabled={disabled}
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
              <Label htmlFor="cache-timezone">{t('schedule.timezone')}</Label>
              <Input
                id="cache-timezone"
                className="font-mono"
                value={schedule.timezone}
                disabled={disabled}
                onChange={(event) =>
                  setSchedule((current) => ({ ...current, timezone: event.target.value }))
                }
              />
            </div>
          </div>

          <p className="text-xs text-muted-foreground">{t('schedule.help')}</p>
        </fieldset>
      )}

      {errorMessage && (
        <p role="alert" className="text-xs text-destructive">
          {errorMessage}
        </p>
      )}

      <div>
        <Button onClick={submit} disabled={disabled || saving}>
          {saving ? t('saving') : t('save')}
        </Button>
      </div>
    </div>
  );
}

/**
 * The inherited-from badge. It always renders — including when this level owns
 * the policy — so the reader never has to infer where a value came from.
 */
export function EffectiveBadge({
  effective,
  inherited,
}: {
  effective: CachePolicy;
  inherited: boolean;
}) {
  const { t } = useTranslation('cache');

  const summary =
    effective.mode === 'off'
      ? t('summary.off')
      : effective.mode === 'scheduled'
        ? t('summary.scheduled')
        : effective.mode === 'adaptive'
          ? t('summary.adaptive', { times: effective.times })
          : t('summary.ttl', { seconds: effective.ttlS });

  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs"
    >
      <span className="text-muted-foreground">{t('effective.label')}</span>
      <span className="font-medium text-foreground">{summary}</span>
      <span className="rounded-full border border-border px-2 py-0.5 text-muted-foreground">
        {inherited
          ? t('effective.inheritedFrom', { level: t(`levels.${effective.source}`) })
          : t('effective.setHere')}
      </span>
    </div>
  );
}

/** Drop the parts that do not belong to the kind — the server ignores them. */
function normalize(schedule: CacheSchedule): CacheSchedule {
  return {
    ...schedule,
    weekday: schedule.kind === 'weekly' ? (schedule.weekday ?? 1) : null,
    monthday: schedule.kind === 'monthly' ? (schedule.monthday ?? 1) : null,
  };
}
