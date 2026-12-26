import type { TFunction } from 'i18next';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { SCHEDULE_KINDS, type ScheduleKind } from '../types';

/** A shorter month uses its last day. */
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);
const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];

export const smallSelect =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** Something that is sent by itself, as the server keeps when. */
export interface Scheduled {
  scheduleKind: ScheduleKind;
  /** 0-23, in `timezone`. */
  hour: number;
  /** 0 = Sunday … 6 = Saturday. Only set for `weekly`. */
  weekday: number | null;
  /** 1-31. A shorter month uses its last day. */
  monthday: number | null;
  /** IANA identifier the cadence is expressed in. */
  timezone: string;
}

/** The same while it is edited: no day is forgotten until it is saved. */
export type Schedule = Scheduled & { weekday: number; monthday: number };

function browserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

export const startingSchedule = (of: Scheduled | null): Schedule => ({
  scheduleKind: of?.scheduleKind ?? 'daily',
  hour: of?.hour ?? 8,
  weekday: of?.weekday ?? 1,
  monthday: of?.monthday ?? 1,
  timezone: of?.timezone ?? browserTimezone(),
});

/** Only the part that belongs to the kind is sent. */
export const scheduleToSend = (form: Schedule): Scheduled => ({
  scheduleKind: form.scheduleKind,
  hour: form.hour,
  weekday: form.scheduleKind === 'weekly' ? form.weekday : null,
  monthday: form.scheduleKind === 'monthly' ? form.monthday : null,
  timezone: form.timezone,
});

/** Takes the `t` of the notifications. */
export function cadence(of: Scheduled, t: TFunction<'notifications'>): string {
  const hour = `${String(of.hour).padStart(2, '0')}:00`;
  if (of.scheduleKind === 'weekly') {
    return t('schedule.weeklyAt', { day: t(`weekday.${of.weekday ?? 0}`), hour });
  }
  if (of.scheduleKind === 'monthly') {
    return t('schedule.monthlyAt', { day: of.monthday ?? 1, hour });
  }
  if (of.scheduleKind === 'hourly') return t('schedule.everyHour');
  return t('schedule.dailyAt', { hour });
}

export function ScheduleFields({
  value,
  onChange,
}: {
  value: Schedule;
  onChange: (change: Partial<Schedule>) => void;
}) {
  const { t } = useTranslation('notifications');
  const id = useId();
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="space-y-1">
        <Label htmlFor={`${id}-kind`} className="text-xs">
          {t('schedule.kindLabel')}
        </Label>
        <select
          id={`${id}-kind`}
          className={`${smallSelect} w-full`}
          value={value.scheduleKind}
          onChange={(e) => onChange({ scheduleKind: e.target.value as ScheduleKind })}
        >
          {SCHEDULE_KINDS.map((kind) => (
            <option key={kind} value={kind}>
              {t(`schedule.kind.${kind}`)}
            </option>
          ))}
        </select>
      </div>

      {value.scheduleKind !== 'hourly' && (
        <div className="space-y-1">
          <Label htmlFor={`${id}-hour`} className="text-xs">
            {t('schedule.hourLabel')}
          </Label>
          <select
            id={`${id}-hour`}
            className={`${smallSelect} w-full`}
            value={value.hour}
            onChange={(e) => onChange({ hour: Number(e.target.value) })}
          >
            {HOURS.map((hour) => (
              <option key={hour} value={hour}>
                {String(hour).padStart(2, '0')}:00
              </option>
            ))}
          </select>
        </div>
      )}

      {value.scheduleKind === 'weekly' && (
        <div className="space-y-1">
          <Label htmlFor={`${id}-weekday`} className="text-xs">
            {t('schedule.weekdayLabel')}
          </Label>
          <select
            id={`${id}-weekday`}
            className={`${smallSelect} w-full`}
            value={value.weekday}
            onChange={(e) => onChange({ weekday: Number(e.target.value) })}
          >
            {WEEKDAYS.map((day) => (
              <option key={day} value={day}>
                {t(`weekday.${day}`)}
              </option>
            ))}
          </select>
        </div>
      )}

      {value.scheduleKind === 'monthly' && (
        <div className="space-y-1">
          <Label htmlFor={`${id}-monthday`} className="text-xs">
            {t('schedule.monthdayLabel')}
          </Label>
          <select
            id={`${id}-monthday`}
            className={`${smallSelect} w-full`}
            value={value.monthday}
            onChange={(e) => onChange({ monthday: Number(e.target.value) })}
          >
            {MONTH_DAYS.map((day) => (
              <option key={day} value={day}>
                {day}
              </option>
            ))}
          </select>
          {value.monthday > 28 && (
            <p className="text-xs text-muted-foreground">{t('schedule.shorterMonth')}</p>
          )}
        </div>
      )}

      <div className="space-y-1">
        <Label htmlFor={`${id}-timezone`} className="text-xs">
          {t('schedule.timezoneLabel')}
        </Label>
        <Input
          id={`${id}-timezone`}
          className="h-8 font-mono text-xs"
          value={value.timezone}
          onChange={(e) => onChange({ timezone: e.target.value })}
        />
      </div>
    </div>
  );
}
