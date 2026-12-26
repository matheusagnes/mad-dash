import { useTranslation } from 'react-i18next';
import type { Check } from '@/features/lake/types';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';

type Kind = Check['kind'];

const KINDS: Kind[] = ['rows', 'drop', 'unique', 'filled'];
const START: Record<Kind, number> = { rows: 1, drop: 50, unique: 0, filled: 0 };

/** What has to be true of the new rows, and whether they wait for somebody when it is not. */
export function ChecksFields({
  checks,
  columns,
  onChange,
}: {
  checks: Check[];
  /** Of the answer, or none before the query ran. */
  columns: string[];
  onChange: (checks: Check[]) => void;
}) {
  const { t } = useTranslation('transforms');
  const holds = checks.every((check) => check.holds);
  const change = (kind: Kind, edited: Partial<Check> | null) => {
    const others = checks.filter((check) => check.kind !== kind);
    const now = checks.find((check) => check.kind === kind) ?? {
      kind,
      columns: [],
      limit: START[kind],
      holds,
    };
    onChange(edited === null ? others : [...others, { ...now, ...edited }]);
  };

  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="mb-1 text-sm font-semibold">{t('checks.title')}</legend>
      <p className="text-sm text-muted-foreground">{t('checks.hint')}</p>
      {KINDS.map((kind) => {
        const check = checks.find((one) => one.kind === kind);
        const about = kind === 'unique' || kind === 'filled';
        const names = [...new Set([...columns, ...(check?.columns ?? [])])];
        return (
          <div key={kind} className="flex flex-col gap-2">
            <label className="flex items-start gap-2 text-sm">
              <Checkbox
                className="mt-0.5"
                checked={check !== undefined}
                disabled={about && names.length === 0}
                onCheckedChange={(on) => change(kind, on === true ? {} : null)}
              />
              <span>
                {t(`checks.${kind}`)}
                {about && names.length === 0 && (
                  <span className="block text-xs text-muted-foreground">{t('how.runFirst')}</span>
                )}
              </span>
            </label>
            {check && !about && (
              <label className="ml-6 flex flex-wrap items-center gap-2 text-sm">
                {t(`checks.${kind}Limit`)}
                <Input
                  type="number"
                  className="w-32"
                  min={kind === 'rows' ? 1 : 0}
                  max={kind === 'drop' ? 100 : undefined}
                  value={check.limit}
                  onChange={(event) =>
                    change(kind, { limit: Math.max(0, Math.trunc(Number(event.target.value))) })
                  }
                />
              </label>
            )}
            {check && about && (
              <fieldset className="ml-6 flex flex-wrap gap-x-4 gap-y-2">
                <legend className="sr-only">{t(`checks.${kind}`)}</legend>
                {names.map((name) => (
                  <label key={name} className="flex min-w-0 items-center gap-2 text-sm">
                    <Checkbox
                      checked={check.columns.includes(name)}
                      onCheckedChange={(on) =>
                        change(kind, {
                          columns:
                            on === true
                              ? [...check.columns, name]
                              : check.columns.filter((one) => one !== name),
                        })
                      }
                    />
                    <span className="break-all">{name}</span>
                  </label>
                ))}
              </fieldset>
            )}
          </div>
        );
      })}
      {checks.length > 0 && (
        <fieldset className="flex flex-col gap-2 rounded-lg border border-border p-4">
          <legend className="px-1 text-sm font-medium">{t('checks.fails')}</legend>
          {[true, false].map((value) => (
            <label key={String(value)} className="flex items-start gap-2 text-sm">
              <input
                type="radio"
                name="transform-holds"
                className="mt-1"
                checked={holds === value}
                onChange={() => onChange(checks.map((check) => ({ ...check, holds: value })))}
              />
              {t(value ? 'checks.holds' : 'checks.anyway')}
            </label>
          ))}
        </fieldset>
      )}
    </fieldset>
  );
}

/** One that has no column chosen tells nothing yet. */
export const isWhole = (check: Check) =>
  (check.kind !== 'unique' && check.kind !== 'filled') || check.columns.length > 0;
