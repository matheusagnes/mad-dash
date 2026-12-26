import type { TFunction } from 'i18next';
import type { Schedule } from './types';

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
