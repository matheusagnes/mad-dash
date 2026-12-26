// When something happens, in its parts: the clock of a place is what is kept, so "every Monday at
// 08:00 in São Paulo" goes on being true when the clocks change.
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { STEPS } from '../schedule';
import type { Schedule, ScheduleKind } from '../types';

const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);
const HOURS = Array.from({ length: 24 }, (_, i) => i);
const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];

const inputCls =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

interface Props {
  idPrefix: string;
  kinds: ScheduleKind[];
  value: Schedule;
  onChange: (change: Partial<Schedule>) => void;
}

export function ScheduleFields({ idPrefix, kinds, value, onChange }: Props) {
  const { t } = useTranslation('notifications');
  const { kind } = value;

  const choice = (
    name: 'every' | 'hour' | 'weekday' | 'monthday',
    options: number[],
    chosen: number,
    text: (option: number) => string,
  ) => (
    <div className="space-y-1">
      <Label htmlFor={`${idPrefix}-${name}`} className="text-xs">
        {t(`schedule.${name}Label`)}
      </Label>
      <select
        id={`${idPrefix}-${name}`}
        className={`${inputCls} w-full`}
        value={chosen}
        onChange={(e) => onChange({ [name]: Number(e.target.value) })}
      >
        {options.map((option) => (
          <option key={option} value={option}>
            {text(option)}
          </option>
        ))}
      </select>
      {name === 'monthday' && chosen > 28 && (
        <p className="text-xs text-muted-foreground">{t('schedule.shorterMonth')}</p>
      )}
    </div>
  );

  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="space-y-1">
        <Label htmlFor={`${idPrefix}-kind`} className="text-xs">
          {t('schedule.kindLabel')}
        </Label>
        <select
          id={`${idPrefix}-kind`}
          className={`${inputCls} w-full`}
          value={kind}
          onChange={(e) => onChange({ kind: e.target.value as ScheduleKind })}
        >
          {kinds.map((one) => (
            <option key={one} value={one}>
              {t(`schedule.kind.${one}`)}
            </option>
          ))}
        </select>
      </div>

      {kind === 'minutes' &&
        choice('every', STEPS, value.every ?? 15, (count) => t('schedule.minutes', { count }))}
      {['daily', 'weekly', 'monthly'].includes(kind) &&
        choice('hour', HOURS, value.hour, (hour) => `${String(hour).padStart(2, '0')}:00`)}
      {kind === 'weekly' &&
        choice('weekday', WEEKDAYS, value.weekday ?? 1, (day) => t(`weekday.${day}`))}
      {kind === 'monthly' && choice('monthday', MONTH_DAYS, value.monthday ?? 1, String)}
      {kind === 'cron' && (
        <div className="space-y-1">
          <Label htmlFor={`${idPrefix}-cron`} className="text-xs">
            {t('schedule.cronLabel')}
          </Label>
          <Input
            id={`${idPrefix}-cron`}
            className="h-8 font-mono text-xs"
            placeholder="0 9 * * 1-5"
            maxLength={100}
            spellCheck={false}
            aria-describedby={`${idPrefix}-cron-hint`}
            value={value.cron ?? ''}
            onChange={(e) => onChange({ cron: e.target.value })}
          />
          <p id={`${idPrefix}-cron-hint`} className="text-[10px] text-muted-foreground">
            {t('schedule.cronHint')}
          </p>
        </div>
      )}

      {kind !== 'minutes' && (
        <div className="space-y-1">
          <Label htmlFor={`${idPrefix}-timezone`} className="text-xs">
            {t('schedule.timezoneLabel')}
          </Label>
          <Input
            id={`${idPrefix}-timezone`}
            className="h-8 font-mono text-xs"
            value={value.timezone}
            onChange={(e) => onChange({ timezone: e.target.value })}
          />
        </div>
      )}
    </div>
  );
}
