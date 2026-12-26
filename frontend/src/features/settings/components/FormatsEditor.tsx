/** Where weeks begin, and how the organization writes dates and numbers. */
import { useId, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { DATE_FORMATS, type Formats, NUMBER_FORMATS } from '@/shared/formats';
import { Label } from '@/shared/ui/label';

const DATES = {
  dmy: '31/12/2026',
  mdy: '12/31/2026',
  ymd: '2026-12-31',
  'dmy-dots': '31.12.2026',
} satisfies Record<(typeof DATE_FORMATS)[number], string>;
const NUMBERS = {
  comma: '1,234.56',
  point: '1.234,56',
  space: '1\u00a0234,56',
} satisfies Record<(typeof NUMBER_FORMATS)[number], string>;

interface Props {
  formats: Formats;
  disabled: boolean;
  isReadOnly: boolean;
  onChange: (formats: Formats) => void;
}

export function FormatsEditor({ formats, disabled, isReadOnly, onChange }: Props) {
  const { t, i18n } = useTranslation('settings');
  const id = useId();
  const dayName = new Intl.DateTimeFormat(i18n.language, { weekday: 'long', timeZone: 'UTC' });
  const save = (part: keyof Formats, value: string) => {
    const next: Formats = { ...formats, [part]: part === 'firstWeekday' ? Number(value) : value };
    if (value === '') delete next[part];
    onChange(next);
  };
  const choice = (part: keyof Formats, empty: string, options: ReactNode) => (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={`${id}-${part}`}>{t(`organization.formats.${part}`)}</Label>
      <NativeSelect
        id={`${id}-${part}`}
        disabled={disabled}
        value={String(formats[part] ?? '')}
        onChange={(event) => save(part, event.target.value)}
      >
        <option value="">{empty}</option>
        {options}
      </NativeSelect>
    </div>
  );

  return (
    <div className="flex flex-col gap-3 rounded-lg border border-border p-4">
      <div>
        <h3 className="text-sm font-medium text-foreground">{t('organization.formats.label')}</h3>
        <p className="max-w-prose text-xs text-muted-foreground">
          {t('organization.formats.help')}
        </p>
      </div>
      <div className="grid gap-4 sm:grid-cols-3">
        {choice(
          'firstWeekday',
          // The 4th of January of 2026 is a Sunday.
          dayName.format(Date.UTC(2026, 0, 5)),
          [0, 6].map((day) => (
            <option key={day} value={day}>
              {dayName.format(Date.UTC(2026, 0, 4 + day))}
            </option>
          )),
        )}
        {choice(
          'dates',
          t('organization.formats.ofLanguage'),
          DATE_FORMATS.map((one) => (
            <option key={one} value={one}>
              {DATES[one]}
            </option>
          )),
        )}
        {choice(
          'numbers',
          t('organization.formats.ofLanguage'),
          NUMBER_FORMATS.map((one) => (
            <option key={one} value={one}>
              {NUMBERS[one]}
            </option>
          )),
        )}
      </div>
      <p className="text-xs text-muted-foreground">
        {t(isReadOnly ? 'organization.formats.adminOnly' : 'organization.formats.weekHint')}
      </p>
    </div>
  );
}
