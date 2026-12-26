import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import type { Mode } from '../types';

export interface How {
  mode: Mode;
  changedColumn: string;
  overlap: number;
  key: string[];
}

export interface Known {
  name: string;
  type: string;
}

const MARKS = ['date', 'datetime', 'number'];

/** All of the rows each time, or only the ones that changed, and how to tell them. */
export function HowFields({
  how,
  columns,
  onChange,
}: {
  how: How;
  /** Of the answer, or none before the query ran. */
  columns: Known[];
  onChange: (how: How) => void;
}) {
  const { t } = useTranslation('transforms');
  const marks = columns.filter(({ type }) => MARKS.includes(type));
  const suggested = (marks.find(({ type }) => type !== 'number') ?? marks[0])?.name ?? '';
  const isNumber = columns.find(({ name }) => name === how.changedColumn)?.type === 'number';
  const changed = how.mode === 'changed';

  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="mb-2 text-sm font-semibold">{t('how.title')}</legend>
      {(['whole', 'changed'] as const).map((mode) => (
        <label key={mode} className="flex items-start gap-2 text-sm">
          <input
            type="radio"
            name="transform-mode"
            className="mt-1"
            checked={how.mode === mode}
            disabled={mode === 'changed' && marks.length === 0 && !changed}
            onChange={() =>
              onChange({ ...how, mode, changedColumn: how.changedColumn || suggested })
            }
          />
          <span>
            {t(`how.${mode}`)}
            <span className="block text-xs text-muted-foreground">
              {t(
                mode === 'changed' && marks.length === 0 && !changed
                  ? columns.length === 0
                    ? 'how.runFirst'
                    : 'how.noDate'
                  : `how.${mode}Hint`,
              )}
            </span>
          </span>
        </label>
      ))}
      {changed && (
        <div className="flex flex-col gap-4 rounded-lg border border-border p-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex min-w-0 flex-col gap-1.5">
              <Label htmlFor="transform-changed">{t('how.column')}</Label>
              <NativeSelect
                id="transform-changed"
                value={how.changedColumn}
                onChange={(event) => onChange({ ...how, changedColumn: event.target.value })}
              >
                {marks.map(({ name }) => (
                  <option key={name}>{name}</option>
                ))}
              </NativeSelect>
            </div>
            <div className="flex min-w-0 flex-col gap-1.5">
              <Label htmlFor="transform-overlap">
                {t(isNumber ? 'how.overlapNumber' : 'how.overlap')}
              </Label>
              <Input
                id="transform-overlap"
                type="number"
                min={0}
                max={1_000_000_000}
                value={how.overlap}
                aria-describedby="transform-overlap-hint"
                onChange={(event) =>
                  onChange({ ...how, overlap: Math.max(0, Math.trunc(Number(event.target.value))) })
                }
              />
              <p id="transform-overlap-hint" className="text-xs text-muted-foreground">
                {t('how.overlapHint')}
              </p>
            </div>
          </div>
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-medium">{t('how.key')}</legend>
            <p className="text-xs text-muted-foreground">{t('how.keyHint')}</p>
            <div className="flex flex-wrap gap-x-4 gap-y-2">
              {columns.map(({ name }) => (
                <label key={name} className="flex min-w-0 items-center gap-2 text-sm">
                  <Checkbox
                    checked={how.key.includes(name)}
                    onCheckedChange={(on) =>
                      onChange({
                        ...how,
                        key:
                          on === true ? [...how.key, name] : how.key.filter((one) => one !== name),
                      })
                    }
                  />
                  <span className="break-all">{name}</span>
                </label>
              ))}
            </div>
          </fieldset>
          <p className="text-xs text-muted-foreground">{t('how.deleted')}</p>
        </div>
      )}
    </fieldset>
  );
}
