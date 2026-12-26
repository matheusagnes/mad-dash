/**
 * The conditions of a metric or of a segment, one under the other: all of them have to be
 * true. A metric may also take the ones of a segment, by its name.
 */
import { Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { DateFilterValue } from '@/features/widgets/components/DateFilterValue';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { useModelStore } from '../model-store';
import {
  FILTER_OPS,
  FILTER_OP_LABELS,
  type FilterOp,
  type MetricCondition,
  type MetricFilter,
  type Segment,
} from '../types';
import { NativeSelect } from './NativeSelect';

const VALUELESS_OPS: readonly FilterOp[] = ['is_null', 'is_not_null'];
const LIST_OPS: readonly FilterOp[] = ['in', 'not_in', 'between'];

function valueForOperator(op: FilterOp, value: unknown): unknown {
  if (VALUELESS_OPS.includes(op)) return undefined;
  const values = Array.isArray(value) ? value : [value ?? ''];
  if (op === 'between') return [values[0] ?? '', values[1] ?? ''];
  if (LIST_OPS.includes(op)) return values.length > 0 ? values : [''];
  return values[0] ?? '';
}

/** The operator of a condition and what it is compared with. */
function FilterValue({
  row,
  index,
  onChange,
}: {
  row: MetricFilter;
  index: number;
  onChange: (patch: Partial<MetricFilter>) => void;
}) {
  const { t } = useTranslation('models');
  const type = useModelStore(
    (state) => state.definition.fields.find((field) => field.name === row.field)?.type,
  );
  // A list of days is written one by one; every other value of a date is in the picker.
  const picksDates =
    (type === 'date' || type === 'datetime') && row.op !== 'in' && row.op !== 'not_in';

  return (
    <>
      <NativeSelect
        aria-label={t('metricsTab.filterOp')}
        value={row.op}
        onChange={(event) => {
          const op = event.target.value as FilterOp;
          onChange({ op, value: valueForOperator(op, row.value) });
        }}
      >
        {FILTER_OPS.map((op) => (
          <option key={op} value={op}>
            {t(`metricsTab.ops.${FILTER_OP_LABELS[op]}`)}
          </option>
        ))}
      </NativeSelect>
      {picksDates && !VALUELESS_OPS.includes(row.op) && (
        <DateFilterValue
          op={row.op}
          value={String([row.value].flat()[0] ?? '')}
          value2={String([row.value].flat()[1] ?? '')}
          label={t('metricsTab.filterValue')}
          onChange={({ op, value, value2 }) =>
            onChange({
              op,
              value: op === 'between' ? [value, value2] : value,
            })
          }
        />
      )}
      {!picksDates && LIST_OPS.includes(row.op) && (
        <div className="flex w-full flex-col gap-2">
          {(Array.isArray(row.value) ? row.value : [row.value ?? '']).map(
            (value, valueIndex, values) => (
              <div key={valueIndex} className="flex items-center gap-2">
                <Input
                  aria-label={t('metricsTab.listValue', {
                    condition: index + 1,
                    index: valueIndex + 1,
                  })}
                  value={String(value ?? '')}
                  onChange={(event) =>
                    onChange({
                      value: values.map((entry, i) =>
                        i === valueIndex ? event.target.value : entry,
                      ),
                    })
                  }
                />
                {row.op !== 'between' && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    aria-label={t('metricsTab.removeValue', {
                      index: valueIndex + 1,
                    })}
                    onClick={() =>
                      onChange({
                        value: values.filter((_, i) => i !== valueIndex),
                      })
                    }
                  >
                    <X aria-hidden className="h-4 w-4" />
                  </Button>
                )}
              </div>
            ),
          )}
          {row.op !== 'between' && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="self-start"
              disabled={Array.isArray(row.value) && row.value.length >= 200}
              onClick={() =>
                onChange({
                  value: [...(Array.isArray(row.value) ? row.value : []), ''],
                })
              }
            >
              {t('metricsTab.addValue')}
            </Button>
          )}
        </div>
      )}
      {!picksDates && !VALUELESS_OPS.includes(row.op) && !LIST_OPS.includes(row.op) && (
        <Input
          aria-label={t('metricsTab.filterValue')}
          value={typeof row.value === 'string' ? row.value : String(row.value ?? '')}
          onChange={(event) => onChange({ value: event.target.value })}
          placeholder={t('metricsTab.valuePlaceholder')}
          className="w-40"
        />
      )}
    </>
  );
}

const SEGMENT = 'segment:';

export function ConditionRows({
  rows,
  onChange,
  segments = [],
  error,
}: {
  rows: MetricCondition[];
  onChange: (rows: MetricCondition[]) => void;
  segments?: readonly Segment[];
  error?: string;
}) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);

  const put = (index: number, next: MetricCondition) =>
    onChange(rows.map((row, i) => (i === index ? next : row)));
  const pick = (index: number, value: string) => {
    const row = rows[index]!;
    if (value.startsWith(SEGMENT)) put(index, { segment: value.slice(SEGMENT.length) });
    else
      put(index, 'field' in row ? { ...row, field: value } : { field: value, op: '=', value: '' });
  };
  const options = fields.map((field) => (
    <option key={field.name} value={field.name}>
      {field.name}
    </option>
  ));

  return (
    <>
      {rows.map((row, index) => (
        <div key={index} className="flex flex-wrap items-center gap-2">
          <NativeSelect
            aria-label={t('metricsTab.filterField')}
            value={'segment' in row ? SEGMENT + row.segment : row.field}
            onChange={(event) => pick(index, event.target.value)}
          >
            <option value="">{t('metricsTab.pickField')}</option>
            {segments.length === 0 ? (
              options
            ) : (
              <>
                <optgroup label={t('tabs.segments')}>
                  {segments.map((segment) => (
                    <option key={segment.name} value={SEGMENT + segment.name}>
                      {segment.label}
                    </option>
                  ))}
                </optgroup>
                <optgroup label={t('tabs.fields')}>{options}</optgroup>
              </>
            )}
          </NativeSelect>
          {'field' in row && (
            <FilterValue
              row={row}
              index={index}
              onChange={(patch) => put(index, { ...row, ...patch })}
            />
          )}
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-label={t('metricsTab.removeCondition')}
            onClick={() => onChange(rows.filter((_, i) => i !== index))}
          >
            <X aria-hidden className="h-4 w-4" />
          </Button>
        </div>
      ))}
      {error && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="self-start"
        onClick={() => onChange([...rows, { field: '', op: '=', value: '' }])}
      >
        <Plus aria-hidden className="h-4 w-4" />
        {t('metricsTab.addCondition')}
      </Button>
    </>
  );
}
