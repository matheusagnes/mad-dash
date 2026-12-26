/**
 * The value of a condition on a date, in the builder, the explorer and the
 * metrics. "Is" and "between" are one question to a person — which days — so
 * both open the same picker, and what is picked decides the operator that says
 * it: a period, two dates, or only one end.
 */
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';

type RangeOp = '=' | 'between' | '>=' | '<=';

export interface DateCondition<Op extends string> {
  op: Op;
  value: string;
  value2: string;
}

/** Two fixed dates, one of them, or a period, as the operators of a filter. */
export function conditionOf(picked: string): DateCondition<RangeOp> {
  const at = picked.indexOf('..');
  if (at < 0) return { op: '=', value: picked, value2: '' };
  const [from, to] = [picked.slice(0, at), picked.slice(at + 2)];
  if (to === '') return { op: from === '' ? '=' : '>=', value: from, value2: '' };
  if (from === '') return { op: '<=', value: to, value2: '' };
  return { op: 'between', value: from, value2: to };
}

export function DateFilterValue<Op extends string>({
  op,
  value,
  value2,
  label,
  onChange,
}: DateCondition<Op | RangeOp> & {
  label: string;
  onChange: (condition: DateCondition<Op | RangeOp>) => void;
}) {
  const range = op === '=' || op === 'between';
  return (
    <OrganizationPeriodPicker
      label={label}
      value={op === 'between' && (value !== '' || value2 !== '') ? `${value}..${value2}` : value}
      single={!range}
      onChange={(picked) =>
        onChange(range ? conditionOf(picked) : { op, value: picked, value2: '' })
      }
    />
  );
}
