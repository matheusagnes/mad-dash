import type { TFunction } from 'i18next';
import type { DashboardSubscription, Schedule } from './types';

/** The minutes that may go by between two looks at a number. */
export const STEPS = [1, 2, 5, 10, 15, 20, 30];

export function browserTimezone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
}

export function scheduleLabel(schedule: Schedule, t: TFunction<'notifications'>): string {
  const hour = `${String(schedule.hour).padStart(2, '0')}:00`;
  switch (schedule.kind) {
    case 'minutes':
      return t('schedule.everyMinutes', { count: schedule.every ?? 15 });
    case 'hourly':
      return t('schedule.everyHour');
    case 'weekly':
      return t('schedule.weeklyAt', { day: t(`weekday.${schedule.weekday ?? 0}`), hour });
    case 'monthly':
      return t('schedule.monthlyAt', { day: schedule.monthday ?? 1, hour });
    case 'cron':
      return `cron ${schedule.cron ?? ''}`;
    default:
      return t('schedule.dailyAt', { hour });
  }
}

/** With only the parts of its kind: the server refuses or forgets the others. */
export function cleanSchedule({ kind, hour, weekday, monthday, timezone, every, cron }: Schedule) {
  return {
    kind,
    hour,
    weekday: kind === 'weekly' ? (weekday ?? 1) : null,
    monthday: kind === 'monthly' ? (monthday ?? 1) : null,
    timezone,
    ...(kind === 'minutes' ? { every: every ?? 15 } : {}),
    ...(kind === 'cron' ? { cron: (cron ?? '').trim() } : {}),
  } satisfies Schedule;
}

type Saved = Pick<
  DashboardSubscription,
  'scheduleKind' | 'hour' | 'weekday' | 'monthday' | 'timezone'
>;

/** The one of a subscription, or where a new one begins. */
export const scheduleOf = (saved: Saved | null | undefined): Schedule => ({
  kind: saved?.scheduleKind ?? 'daily',
  hour: saved?.hour ?? 8,
  weekday: saved?.weekday ?? 1,
  monthday: saved?.monthday ?? 1,
  timezone: saved?.timezone ?? browserTimezone(),
});

/** As a subscription is sent. */
export function subscriptionSchedule(schedule: Schedule) {
  const { kind, ...parts } = cleanSchedule(schedule);
  return { scheduleKind: kind, ...parts };
}
