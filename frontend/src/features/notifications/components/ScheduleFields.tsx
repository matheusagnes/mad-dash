import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import type { Schedule } from '../schedule';
import { SCHEDULE_KINDS, type ScheduleKind } from '../types';

/** A shorter month uses its last day. */
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);
const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];

const selectCls =
  'h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

interface Props {
  idPrefix: string;
  value: Schedule;
  onChange: (changed: Partial<Schedule>) => void;
  kinds?: readonly ScheduleKind[];
}

export function ScheduleFields({ idPrefix, value, onChange, kinds = SCHEDULE_KINDS }: Props) {
  const { t } = useTranslation('notifications');
  const id = (field: string) => `${idPrefix}-${field}`;
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="space-y-1">
        <Label htmlFor={id('kind')} className="text-xs">
          {t('schedule.kindLabel')}
        </Label>
        <select
          id={id('kind')}
          className={selectCls}
          value={value.scheduleKind}
          onChange={(e) => onChange({ scheduleKind: e.target.value as ScheduleKind })}
        >
          {kinds.map((kind) => (
            <option key={kind} value={kind}>
              {t(`schedule.kind.${kind}`)}
            </option>
          ))}
        </select>
      </div>

      {value.scheduleKind !== 'hourly' && (
        <div className="space-y-1">
          <Label htmlFor={id('hour')} className="text-xs">
            {t('schedule.hourLabel')}
          </Label>
          <select
            id={id('hour')}
            className={selectCls}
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
          <Label htmlFor={id('weekday')} className="text-xs">
            {t('schedule.weekdayLabel')}
          </Label>
          <select
            id={id('weekday')}
            className={selectCls}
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
          <Label htmlFor={id('monthday')} className="text-xs">
            {t('schedule.monthdayLabel')}
          </Label>
          <select
            id={id('monthday')}
            className={selectCls}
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
        <Label htmlFor={id('timezone')} className="text-xs">
          {t('schedule.timezoneLabel')}
        </Label>
        <Input
          id={id('timezone')}
          className="h-8 font-mono text-xs"
          value={value.timezone}
          onChange={(e) => onChange({ timezone: e.target.value })}
        />
      </div>
    </div>
  );
}
