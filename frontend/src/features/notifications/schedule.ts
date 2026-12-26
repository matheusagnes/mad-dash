import type { ScheduleKind } from './types';

/** When it goes out, as the parts of a clock on the wall, which survive daylight saving. */
export interface Schedule {
  scheduleKind: ScheduleKind;
  hour: number;
  weekday: number;
  monthday: number;
  timezone: string;
}

type Saved = Omit<Schedule, 'weekday' | 'monthday'> & {
  weekday: number | null;
  monthday: number | null;
};

function browserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

export const scheduleOf = (saved: Saved | null | undefined): Schedule => ({
  scheduleKind: saved?.scheduleKind ?? 'daily',
  hour: saved?.hour ?? 8,
  weekday: saved?.weekday ?? 1,
  monthday: saved?.monthday ?? 1,
  timezone: saved?.timezone ?? browserTimezone(),
});

/** The day only counts for the kind that uses it. */
export const schedulePayload = ({
  scheduleKind,
  hour,
  weekday,
  monthday,
  timezone,
}: Schedule): Saved => ({
  scheduleKind,
  hour,
  weekday: scheduleKind === 'weekly' ? weekday : null,
  monthday: scheduleKind === 'monthly' ? monthday : null,
  timezone,
});
