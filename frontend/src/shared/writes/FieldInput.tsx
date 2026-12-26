import type { WriteField } from './types';
import { useTranslation } from 'react-i18next';

interface Props {
  field: WriteField;
  id?: string;
  /** Without one, the label of the field is read. */
  label?: string;
  value: string;
  wrong?: string;
  onChange: (text: string) => void;
}

const TYPES: Partial<Record<WriteField['kind'], string>> = {
  date: 'date',
  datetime: 'datetime-local',
  moment: 'datetime-local',
  time: 'time',
};

export function FieldInput({ field, id, label, value, wrong, onChange }: Props) {
  const { t } = useTranslation('writes');
  const same = {
    id,
    className: 'wr-input',
    'aria-label': id ? undefined : (label ?? field.label),
    'aria-invalid': wrong ? true : undefined,
    'aria-required': field.required,
    'aria-describedby': wrong && id ? `${id}-wrong` : undefined,
    value,
  };
  const choices =
    field.kind === 'boolean'
      ? [
          ['true', t('filters:yes')],
          ['false', t('filters:no')],
        ]
      : field.options?.map((option) => [option, option]);
  // What the database has may be none of them, and the person has to see it.
  if (choices && value !== '' && !choices.some(([option]) => option === value)) {
    choices.unshift([value, value]);
  }
  if (choices) {
    return (
      <select {...same} onChange={(event) => onChange(event.target.value)}>
        <option value="">{t(field.required || !field.nullable ? 'choose' : 'nothing')}</option>
        {choices.map(([option, name]) => (
          <option key={option} value={option}>
            {name}
          </option>
        ))}
      </select>
    );
  }
  if (id && (field.kind === 'json' || (field.kind === 'text' && (field.maxLength ?? 0) > 200))) {
    return <textarea {...same} rows={4} onChange={(event) => onChange(event.target.value)} />;
  }
  const isNumber = field.kind === 'integer' || field.kind === 'number';
  return (
    <input
      {...same}
      type={field.secret ? 'password' : (TYPES[field.kind] ?? 'text')}
      autoComplete="off"
      step={
        field.kind === 'datetime' || field.kind === 'moment' || field.kind === 'time'
          ? 1
          : undefined
      }
      inputMode={isNumber ? 'decimal' : undefined}
      maxLength={field.maxLength}
      onChange={(event) =>
        // A comma is how many people write decimals, and the server only knows the point.
        onChange(
          field.kind === 'number' ? event.target.value.replace(',', '.') : event.target.value,
        )
      }
    />
  );
}
