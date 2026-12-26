import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import type { Field } from './api';

export const selectClass =
  'h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50';

export const startingValues = (fields: Field[]) =>
  Object.fromEntries(fields.map((field) => [field.name, field.default]));

/** What the way to send the key asks for. The other fields would only confuse. */
function isNeeded(field: Field, values: Record<string, string>): boolean {
  const auth = values.auth;
  if (auth === undefined) return true;
  if (field.name === 'keyName') return auth === 'header' || auth === 'query';
  if (field.name === 'username') return auth === 'basic';
  if (field.name === 'key') return auth !== 'none' && auth !== '';
  return true;
}

export function Fields({
  fields,
  values,
  wrong,
  kept = false,
  onChange,
}: {
  fields: Field[];
  values: Record<string, string>;
  wrong: string[];
  /** The secrets are stored, and stay when nothing is typed. */
  kept?: boolean;
  onChange: (values: Record<string, string>) => void;
}) {
  const { t } = useTranslation('connectors');
  const id = useId();
  return (
    <>
      {fields
        .filter((field) => isNeeded(field, values))
        .map((field) => {
          const bad = wrong.includes(field.name);
          const shared = {
            id: `${id}-${field.name}`,
            value: values[field.name] ?? '',
            'aria-invalid': bad || undefined,
            'aria-describedby': `${id}-${field.name}-hint`,
          };
          const change = (value: string) => onChange({ ...values, [field.name]: value });
          return (
            <div key={field.name} className="flex flex-col gap-2">
              <Label htmlFor={shared.id}>{t(`fields.${field.name}`)}</Label>
              {field.choices.length > 0 ? (
                <select
                  {...shared}
                  className={selectClass}
                  onChange={(event) => change(event.target.value)}
                >
                  {field.choices.map((choice) => (
                    <option key={choice} value={choice}>
                      {t(`choices.${field.name}.${choice}`)}
                    </option>
                  ))}
                </select>
              ) : field.long ? (
                <textarea
                  {...shared}
                  className={`${selectClass} h-24 py-2 font-mono text-xs`}
                  autoComplete="off"
                  spellCheck={false}
                  required={field.required}
                  placeholder={
                    kept ? t('keptSecret') : t(`placeholders.${field.name}`, { defaultValue: '' })
                  }
                  onChange={(event) => change(event.target.value)}
                />
              ) : (
                <Input
                  {...shared}
                  type={field.secret ? 'password' : field.address ? 'url' : 'text'}
                  autoComplete={field.secret ? 'new-password' : 'off'}
                  required={field.required}
                  placeholder={
                    field.secret && kept
                      ? t('keptSecret')
                      : t(`placeholders.${field.name}`, { defaultValue: '' })
                  }
                  onChange={(event) => change(event.target.value)}
                />
              )}
              <p
                id={`${id}-${field.name}-hint`}
                className={
                  bad ? 'text-xs font-medium text-destructive' : 'text-xs text-muted-foreground'
                }
              >
                {bad ? t('wrongField') : t(`hints.${field.name}`, { defaultValue: '' })}
              </p>
            </div>
          );
        })}
    </>
  );
}
