import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Label } from '@/shared/ui/label';
import { KEY_RESOURCES, type KeyResource } from './api';

export type KeyLimits = Partial<Record<KeyResource, 'read' | 'write'>>;

/** What a key may use of the API. Null is all that its role does. */
export function ScopesField({
  value,
  onChange,
}: {
  value: KeyLimits | null;
  onChange: (value: KeyLimits | null) => void;
}) {
  const { t } = useTranslation('apiKeys');
  const id = useId();

  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 text-sm font-medium">{t('scopes')}</legend>
      <label className="flex cursor-pointer items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-1 accent-primary"
          checked={value !== null}
          onChange={(event) => onChange(event.target.checked ? {} : null)}
        />
        <span>
          {t('scopesLimit')}
          <span className="block text-xs text-muted-foreground">{t('scopesHint')}</span>
        </span>
      </label>
      {value !== null && (
        <ul className="flex flex-col divide-y divide-border rounded-md border">
          {KEY_RESOURCES.map((resource) => (
            <li key={resource} className="flex items-center justify-between gap-3 px-3 py-2">
              <Label htmlFor={`${id}-${resource}`} className="min-w-0 text-sm font-normal">
                {t(`resources.${resource}`)}
              </Label>
              <select
                id={`${id}-${resource}`}
                className="h-9 rounded-md border border-input bg-background px-2 text-sm"
                value={value[resource] ?? 'none'}
                onChange={(event) => {
                  const next = { ...value };
                  if (event.target.value === 'none') delete next[resource];
                  else next[resource] = event.target.value as 'read' | 'write';
                  onChange(next);
                }}
              >
                <option value="none">{t('scopeLevels.none')}</option>
                <option value="read">
                  {t(resource === 'sources' ? 'scopeReadsSQL' : 'scopeLevels.read')}
                </option>
                <option value="write">{t('scopeLevels.write')}</option>
              </select>
            </li>
          ))}
        </ul>
      )}
    </fieldset>
  );
}
