/**
 * How a parameter is used in the SQL and what it has when nobody chooses, for the
 * parameters of an analysis and of a SQL model alike.
 */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import { cn } from '@/lib/cn';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { paramNames } from '../../lib/sql-params';
import { PARAM_OPS, type ParamOp, type ValueParamType, type WidgetParam } from '../../types';

type Used = Pick<
  WidgetParam,
  'name' | 'default' | 'required' | 'multiple' | 'column' | 'op' | 'time'
> & { type?: ValueParamType };

interface Props {
  param: Used;
  /** `typing` names what is being typed, for one step of undo. */
  onChange: (patch: Partial<Used>, typing?: string) => void;
  onBlur: () => void;
}

/** Another type compares in other ways, and its values are others. */
export const retyped = (type: ValueParamType): Partial<Used> => ({
  type,
  default: null,
  op: undefined,
  time: undefined,
  multiple: undefined,
});

const isOneOf = (op: ParamOp | undefined) => op === undefined || op === '=' || op === '!=';

/** A list of texts, with one in each line: a comma may be part of a value. */
export function LinesInput({
  value,
  label,
  onChange,
  onBlur,
}: {
  value: Array<string | number | boolean>;
  label: string;
  onChange: (lines: string[]) => void;
  onBlur?: () => void;
}) {
  const linesOf = (text: string) =>
    text
      .split('\n')
      .map((line) => line.trim())
      .filter((line) => line !== '');
  const written = value.join('\n');
  // What is being typed has lines that are not values yet.
  const [text, setText] = useState(written);
  const shown = linesOf(text).join('\n') === written ? text : written;
  const id = useId();
  return (
    <div className="flex flex-col gap-1">
      <Label htmlFor={id} className="text-xs font-normal text-muted-foreground">
        {label}
      </Label>
      <textarea
        id={id}
        rows={Math.min(6, Math.max(2, shown.split('\n').length))}
        value={shown}
        onChange={(event) => {
          setText(event.target.value);
          onChange(linesOf(event.target.value));
        }}
        onBlur={onBlur}
        className={cn(
          'w-full rounded-md border border-input bg-background px-3 py-2 text-sm',
          'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        )}
      />
    </div>
  );
}

function ParamDefaultInput({ param, onChange, onBlur }: Props) {
  const { t } = useTranslation('builder');
  const label = t('params.defaultFor', { name: param.name });
  const { default: value } = param;
  if (param.multiple) {
    const list = Array.isArray(value)
      ? value
      : value === null || value === undefined
        ? []
        : [value];
    return (
      <LinesInput
        label={t('params.defaultLines')}
        value={list}
        onChange={(lines) => onChange({ default: lines.length > 0 ? lines : null }, 'default')}
        onBlur={onBlur}
      />
    );
  }
  const text = value === null || value === undefined ? '' : String(value);
  const change = (next: string) => (next === '' ? null : next);
  if (param.type === 'date' || param.type === 'date_range') {
    return (
      <OrganizationPeriodPicker
        label={label}
        value={text}
        single={param.type === 'date'}
        onChange={(next) => onChange({ default: change(next) })}
      />
    );
  }
  return (
    <Input
      value={text}
      aria-label={label}
      placeholder={t('params.defaultPlaceholder')}
      onChange={(event) => onChange({ default: change(event.target.value) }, 'default')}
      onBlur={onBlur}
    />
  );
}

export function ParamUse(props: Props) {
  const { param, onChange, onBlur } = props;
  const { t } = useTranslation('builder');
  const id = useId();
  const type = param.type ?? 'string';
  const isDate = type === 'date' || type === 'date_range';
  const ops: readonly ParamOp[] = PARAM_OPS[type];

  const toggles: Array<[keyof Used & ('time' | 'multiple' | 'required'), boolean]> = [
    ['time', Boolean(param.column) && isDate],
    ['multiple', type !== 'date_range' && isOneOf(param.op)],
    ['required', true],
  ];

  return (
    <>
      <div className="flex flex-col gap-1">
        <Label htmlFor={id} className="text-xs font-normal text-muted-foreground">
          {t('params.column')}
        </Label>
        <div className={cn('grid gap-2', param.column && ops.length > 1 && 'grid-cols-2')}>
          <Input
            id={id}
            value={param.column ?? ''}
            placeholder={t('params.columnPlaceholder')}
            className="font-mono text-xs"
            onChange={(event) => {
              const column = event.target.value.trim() || undefined;
              onChange(column ? { column } : { column, op: undefined, time: undefined }, 'column');
            }}
            onBlur={onBlur}
          />
          {param.column && ops.length > 1 && (
            <Select
              value={param.op ?? '='}
              onValueChange={(op) =>
                onChange({
                  op: op as ParamOp,
                  ...(isOneOf(op as ParamOp) ? {} : { multiple: undefined, default: null }),
                })
              }
            >
              <SelectTrigger aria-label={t('params.opFor', { name: param.name })}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {ops.map((op) => (
                  <SelectItem key={op} value={op}>
                    {t(`params.ops.${op}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </div>
        <p className="font-mono text-[11px] text-muted-foreground">{example(param)}</p>
      </div>
      <ParamDefaultInput {...props} />
      {toggles.map(
        ([key, isOffered]) =>
          isOffered && (
            <div key={key} className="flex items-center justify-between gap-2">
              <span id={`${id}-${key}`} className="text-xs text-muted-foreground">
                {t(`params.${key}`)}
              </span>
              <Switch
                checked={param[key] === true}
                aria-labelledby={`${id}-${key}`}
                onCheckedChange={(checked) =>
                  onChange({
                    [key]: checked,
                    // A list and one value are not written alike.
                    ...(key === 'multiple' ? { default: null } : {}),
                  })
                }
              />
            </div>
          ),
      )}
    </>
  );
}

/** Where the parameter goes in the SQL. */
function example(param: Used): string {
  if (param.column) return `WHERE :${param.name}`;
  if (param.multiple) return `IN (:${param.name})`;
  return paramNames(param)
    .map((name) => `:${name}`)
    .join('  ');
}
