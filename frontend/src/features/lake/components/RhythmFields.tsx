import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Label } from '@/shared/ui/label';
import type { Rhythm } from '../types';

const HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const INTERVALS = [15, 30, 60, 120, 180, 360, 720];

export const clock = (hour: number) => `${String(hour).padStart(2, '0')}:00`;

/** When a table is copied again. Nothing is null: only when somebody asks. */
export function RhythmFields({
  value,
  shortest,
  timezone,
  title,
  manualHint,
  onChange,
}: {
  value: Rhythm | null;
  shortest: number;
  timezone: string;
  /** The words of what is not a table of the lake. */
  title?: string;
  manualHint?: string;
  onChange: (rhythm: Rhythm | null) => void;
}) {
  const { t } = useTranslation('lake');
  const kind = value?.kind ?? 'manual';
  const zone = value?.kind === 'interval' ? timezone : (value?.timezone ?? timezone);
  const at = value?.kind === 'interval' ? 6 : (value?.hour ?? 6);
  const choose = (chosen: string) => {
    if (chosen === 'manual') return onChange(null);
    if (chosen === 'interval') return onChange({ kind: 'interval', minutes: 60 });
    onChange({
      kind: chosen as Rhythm['kind'],
      hour: at,
      weekday: chosen === 'weekly' ? 1 : null,
      monthday: chosen === 'monthly' ? 1 : null,
      timezone: zone,
    });
  };

  return (
    <fieldset className="flex flex-col gap-3 rounded-lg border border-border p-4">
      <legend className="px-1 text-sm font-medium">{title ?? t('rhythm.title')}</legend>
      <div className="flex flex-wrap gap-3">
        <div className="flex min-w-48 flex-col gap-1.5">
          <Label htmlFor="lake-kind">{t('rhythm.kind')}</Label>
          <NativeSelect
            id="lake-kind"
            value={kind}
            onChange={(event) => choose(event.target.value)}
          >
            {(['daily', 'weekly', 'monthly', 'interval', 'manual'] as const).map((one) => (
              <option key={one} value={one}>
                {t(`rhythm.kinds.${one}`)}
              </option>
            ))}
          </NativeSelect>
        </div>
        {value?.kind === 'interval' && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="lake-minutes">{t('rhythm.each')}</Label>
            <NativeSelect
              id="lake-minutes"
              value={value.minutes}
              onChange={(event) => onChange({ ...value, minutes: Number(event.target.value) })}
            >
              {[...new Set([...INTERVALS, value.minutes ?? 60])]
                .filter((minutes) => minutes >= shortest)
                .sort((a, b) => a - b)
                .map((minutes) => (
                  <option key={minutes} value={minutes}>
                    {minutes % 60 === 0
                      ? t('rhythm.hours', { count: minutes / 60 })
                      : t('rhythm.minutes', { count: minutes })}
                  </option>
                ))}
            </NativeSelect>
          </div>
        )}
        {value?.kind === 'weekly' && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="lake-weekday">{t('rhythm.weekday')}</Label>
            <NativeSelect
              id="lake-weekday"
              value={value.weekday ?? 1}
              onChange={(event) => onChange({ ...value, weekday: Number(event.target.value) })}
            >
              {[1, 2, 3, 4, 5, 6, 0].map((day) => (
                <option key={day} value={day}>
                  {t(`rhythm.days.${day}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
        )}
        {value?.kind === 'monthly' && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="lake-monthday">{t('rhythm.monthday')}</Label>
            <NativeSelect
              id="lake-monthday"
              value={value.monthday ?? 1}
              onChange={(event) => onChange({ ...value, monthday: Number(event.target.value) })}
            >
              {Array.from({ length: 31 }, (_, day) => day + 1).map((day) => (
                <option key={day} value={day}>
                  {day}
                </option>
              ))}
            </NativeSelect>
          </div>
        )}
        {value && value.kind !== 'interval' && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="lake-hour">{t('rhythm.hour')}</Label>
            <NativeSelect
              id="lake-hour"
              value={value.hour ?? 6}
              onChange={(event) => onChange({ ...value, hour: Number(event.target.value) })}
            >
              {HOURS.map((hour) => (
                <option key={hour} value={hour}>
                  {clock(hour)}
                </option>
              ))}
            </NativeSelect>
          </div>
        )}
      </div>
      <p className="text-xs text-muted-foreground">
        {value === null
          ? (manualHint ?? t('rhythm.manualHint'))
          : kind !== 'interval' && t('rhythm.zone', { zone })}
      </p>
    </fieldset>
  );
}
