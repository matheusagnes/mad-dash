/**
 * ModelFiltersSection — v1 filter rows for the model AND pivot kinds: field
 * select, op select scoped by the field's type, value input(s) per op
 * (`between` = two bounds, `in` = comma list, `is_null` = none), and the
 * param-backed option ("usar parâmetro" → param name), which wires
 * spec.params. Incomplete rows simply don't compile into the spec (never
 * block the preview). The store kind picks which draft slice (model.filters /
 * pivot.filters) and which actions the rows edit — same mechanism, same wire
 * shape. A row may also be a segment of the model, which has its own conditions.
 */
import { Plus, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { Dataset, FieldType } from '@/features/datasets/types';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { compileFilter, useBuilderStore, type ModelFilterDraft } from '../../builder-store';
import { isTemporal, MODEL_FILTER_OP_KEYS, opsForFieldType } from '../../lib/model-fields';
import type { ModelFilterOp } from '../../types';
import { DateFilterValue } from '../DateFilterValue';
import { FilterTargets, SEGMENT } from '../FilterTargets';

/** The kind's filter slice + actions (model vs pivot — same draft shape). */
function useFilterSlice() {
  const kind = useBuilderStore((s) => s.kind);
  const store = useBuilderStore();
  const modelFilters = useBuilderStore((s) => s.draft.model.filters);
  const pivotFilters = useBuilderStore((s) => s.draft.pivot.filters);
  if (kind === 'pivot') {
    return {
      filters: pivotFilters,
      add: store.addPivotFilter,
      remove: store.removePivotFilter,
      update: store.updatePivotFilter,
    };
  }
  return {
    filters: modelFilters,
    add: store.addModelFilter,
    remove: store.removeModelFilter,
    update: store.updateModelFilter,
  };
}

function FilterRow({ filter, dataset }: { filter: ModelFilterDraft; dataset: Dataset | null }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const { remove, update } = useFilterSlice();
  const fields = dataset?.definition.fields ?? [];
  const segments = dataset?.definition.segments ?? [];
  // A saved filter does not say the type of its field, and a period reads like a text.
  const fieldType = fields.find((f) => f.name === filter.field)?.type ?? filter.fieldType;
  const ops = opsForFieldType(fieldType);
  const incomplete = compileFilter(filter) === null;

  const setField = (picked: string) => {
    if (picked.startsWith(SEGMENT)) {
      update(filter.id, { segment: picked.slice(SEGMENT.length) });
      return;
    }
    const name = picked;
    const field = fields.find((f) => f.name === name);
    const fieldType: FieldType = field?.type ?? 'string';
    const nextOps = opsForFieldType(fieldType);
    update(filter.id, {
      segment: undefined,
      field: name,
      fieldType,
      // An op the new type does not support resets to equality.
      ...(nextOps.includes(filter.op) ? {} : { op: '=' as ModelFilterOp }),
    });
  };

  const temporal = isTemporal(fieldType);
  const isSegment = filter.segment !== undefined;
  const picked = isSegment ? SEGMENT + filter.segment : filter.field || undefined;
  const needsValue = !isSegment && filter.op !== 'is_null' && !filter.useParam;

  return (
    <div
      className={cn(
        'flex flex-col gap-2 rounded-md border p-2',
        incomplete ? 'border-dashed border-border' : 'border-border',
      )}
    >
      <div className="flex items-center gap-2">
        <Select value={picked} onValueChange={setField}>
          <SelectTrigger aria-label={t('modelFilters.field')} className="h-8 flex-1">
            <SelectValue placeholder={t('modelFilters.pickField')} />
          </SelectTrigger>
          <SelectContent>
            <FilterTargets fields={fields} segments={segments} />
          </SelectContent>
        </Select>
        {isSegment ? null : (
          <Select
            value={filter.op}
            onValueChange={(op) => update(filter.id, { op: op as ModelFilterOp })}
          >
            <SelectTrigger aria-label={t('modelFilters.op')} className="h-8 w-28">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ops.map((op) => (
                <SelectItem key={op} value={op}>
                  {t(`modelFilters.ops.${MODEL_FILTER_OP_KEYS[op]}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        <Button
          variant="ghost"
          size="icon"
          className="h-7 w-7 shrink-0"
          aria-label={t('modelFilters.remove')}
          onClick={() => remove(filter.id)}
        >
          <X aria-hidden className="h-3.5 w-3.5" />
        </Button>
      </div>

      {needsValue && temporal && (
        <DateFilterValue
          op={filter.op}
          value={filter.value}
          value2={filter.value2}
          label={t('modelFilters.value')}
          onChange={(condition) => update(filter.id, condition)}
        />
      )}
      {needsValue && !temporal && filter.op === 'between' && (
        <div className="grid grid-cols-2 gap-2">
          <Input
            className="h-8"
            value={filter.value}
            onChange={(e) => update(filter.id, { value: e.target.value }, 'value')}
            onBlur={() => store.endCoalesce()}
            placeholder={t('modelFilters.valueFrom')}
            aria-label={t('modelFilters.valueFrom')}
          />
          <Input
            className="h-8"
            value={filter.value2}
            onChange={(e) => update(filter.id, { value2: e.target.value }, 'value2')}
            onBlur={() => store.endCoalesce()}
            placeholder={t('modelFilters.valueTo')}
            aria-label={t('modelFilters.valueTo')}
          />
        </div>
      )}
      {needsValue && !temporal && filter.op !== 'between' && (
        <Input
          className="h-8"
          value={filter.value}
          onChange={(e) => update(filter.id, { value: e.target.value }, 'value')}
          onBlur={() => store.endCoalesce()}
          placeholder={filter.op === 'in' ? t('modelFilters.valueList') : t('modelFilters.value')}
          aria-label={t('modelFilters.value')}
        />
      )}

      {!isSegment && filter.op !== 'is_null' && (
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs text-muted-foreground">{t('modelFilters.useParam')}</span>
          <Switch
            checked={filter.useParam}
            onCheckedChange={(useParam) => update(filter.id, { useParam })}
            aria-label={t('modelFilters.useParam')}
          />
        </div>
      )}
      {!isSegment && filter.useParam && filter.op !== 'is_null' && (
        <Input
          className="h-8 font-mono"
          value={filter.param}
          onChange={(e) => update(filter.id, { param: e.target.value }, 'param')}
          onBlur={() => store.endCoalesce()}
          placeholder={t('modelFilters.paramName')}
          aria-label={t('modelFilters.paramName')}
        />
      )}
    </div>
  );
}

export function ModelFiltersSection({ dataset }: { dataset: Dataset | null }) {
  const { t } = useTranslation('builder');
  const { filters, add } = useFilterSlice();
  const firstField = dataset?.definition.fields[0] ?? null;

  return (
    <div className="flex flex-col gap-2">
      {filters.length === 0 && (
        <p className="text-xs text-muted-foreground">{t('modelFilters.empty')}</p>
      )}
      {filters.map((filter) => (
        <FilterRow key={filter.id} filter={filter} dataset={dataset} />
      ))}
      <Button
        variant="ghost"
        size="sm"
        className="h-7 gap-1 self-start px-2 text-xs text-muted-foreground"
        disabled={firstField === null}
        onClick={() => {
          if (firstField) add(firstField.name, firstField.type);
        }}
      >
        <Plus aria-hidden className="h-3.5 w-3.5" />
        {t('modelFilters.add')}
      </Button>
    </div>
  );
}
