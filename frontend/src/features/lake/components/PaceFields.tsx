import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Checkbox } from '@/shared/ui/checkbox';
import { Label } from '@/shared/ui/label';
import { useSay } from '../lib/say';
import type { Pace } from '../types';
import { ChargeField } from './ChargeField';
import { clock } from './RhythmFields';

const HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const SPEEDS = [0, 1_000, 5_000, 20_000, 100_000];

/** How much a copy may ask of the database, and when. It is of all the tables of the origin. */
export function PaceFields({
  value,
  timezone,
  charges,
  onChange,
}: {
  value: Pace;
  timezone: string;
  /** Whether the database charges for what is read. */
  charges: boolean;
  onChange: (pace: Pace) => void;
}) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const { hours } = value;
  const speeds = [...new Set([...SPEEDS, value.rowsPerSecond])].sort((a, b) => a - b);

  return (
    <fieldset className="flex flex-col gap-3 rounded-lg border border-border p-4">
      <legend className="px-1 text-sm font-medium">{t('pace.title')}</legend>
      <p className="text-xs text-muted-foreground">{t('pace.hint')}</p>
      <div className="flex max-w-xs flex-col gap-1.5">
        <Label htmlFor="lake-speed">{t('pace.speed')}</Label>
        <NativeSelect
          id="lake-speed"
          value={value.rowsPerSecond}
          onChange={(event) => onChange({ ...value, rowsPerSecond: Number(event.target.value) })}
        >
          {speeds.map((speed) => (
            <option key={speed} value={speed}>
              {speed === 0 ? t('pace.noLimit') : t('pace.perSecond', { rows: say.count(speed) })}
            </option>
          ))}
        </NativeSelect>
      </div>
      {charges && (
        <ChargeField
          value={value.maxBytes}
          onChange={(maxBytes) => onChange({ ...value, maxBytes })}
        />
      )}
      <div className="flex items-center gap-2">
        <Checkbox
          id="lake-hours"
          checked={hours !== null}
          onCheckedChange={(checked) =>
            onChange({ ...value, hours: checked === true ? { from: 22, to: 6, timezone } : null })
          }
        />
        <Label htmlFor="lake-hours">{t('pace.only')}</Label>
      </div>
      {hours && (
        <div className="flex flex-wrap gap-3">
          {(['from', 'to'] as const).map((end) => (
            <div key={end} className="flex flex-col gap-1.5">
              <Label htmlFor={`lake-${end}`}>{t(`pace.${end}`)}</Label>
              <NativeSelect
                id={`lake-${end}`}
                value={hours[end]}
                onChange={(event) =>
                  onChange({ ...value, hours: { ...hours, [end]: Number(event.target.value) } })
                }
              >
                {HOURS.map((hour) => (
                  <option key={hour} value={hour}>
                    {clock(hour)}
                  </option>
                ))}
              </NativeSelect>
            </div>
          ))}
        </div>
      )}
      {hours && hours.from === hours.to && (
        <p role="alert" className="text-xs text-destructive">
          {t('pace.same')}
        </p>
      )}
    </fieldset>
  );
}
