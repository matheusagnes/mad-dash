/** Colors for the numbers of a column: by a rule, by their size, or with a bar in the cell. */
import { ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import type { Tone } from '@/shared/blocks/types';
import { useBuilderStore } from '../../builder-store';
import { canBorrow } from '../../lib/lenders';
import type { ShownColumn } from '../../lib/shown-columns';
import { RULE_OPS, type Condition, type RuleOp, type ScaleKind } from '../../types';
import { CardPicker } from './CardPicker';
import { ChoiceField, NumberField, Section, SwitchField, TextField } from './fields';

const TONES: Tone[] = ['pos', 'warn', 'neg', 'neutral'];
const WITH_VALUE = new Set<RuleOp>(['=', '!=', '>', '>=', '<', '<=', 'contains']);
const FIXED = '__fixed';
const CARD = '__card';

/** A new one is complete, because the server refuses the ones that are not. */
function begin(col: ShownColumn, kind: Condition['kind']): Condition {
  if (kind === 'scale') return { col: col.name, kind, scale: 'intensity' };
  if (kind === 'bar') return { col: col.name, kind };
  return col.isNumber
    ? { col: col.name, kind, op: '<', value: 0, tone: 'neg' }
    : { col: col.name, kind, op: 'is_null', tone: 'warn' };
}

export function ConditionsEditor({
  columns,
  /** Only cells have room for a scale and for a bar. */
  hasCells,
}: {
  columns: ShownColumn[];
  hasCells: boolean;
}) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const conditions = useBuilderStore((s) => s.draft.display.style.conditions) ?? [];
  const save = (next: Condition[], coalesce?: string) =>
    patchStyle({ conditions: next.length ? next : undefined }, coalesce);
  const first = columns.find((column) => column.isNumber) ?? columns[0];

  return (
    <Section title={t('conditions.title')} isUsed={conditions.length > 0}>
      <p className="text-xs text-muted-foreground">
        {t(first ? 'conditions.hint' : 'conditions.noColumns')}
      </p>
      {conditions.map((condition, i) => (
        <ConditionCard
          key={i}
          name={t('conditions.nth', { n: i + 1 })}
          condition={condition}
          columns={columns}
          hasCells={hasCells}
          onChange={(next) =>
            save(
              conditions.map((other, j) => (j === i ? next : other)),
              `conditions.${i}`,
            )
          }
          onRaise={
            i > 0
              ? () => save(conditions.toSpliced(i, 1).toSpliced(i - 1, 0, condition))
              : undefined
          }
          onRemove={() => save(conditions.toSpliced(i, 1))}
        />
      ))}
      {first && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => save([...conditions, begin(first, 'rule')])}
        >
          <Plus aria-hidden className="h-4 w-4" />
          {t('conditions.add')}
        </Button>
      )}
    </Section>
  );
}

function ConditionCard({
  name,
  condition,
  columns,
  hasCells,
  onChange,
  onRaise,
  onRemove,
}: {
  name: string;
  condition: Condition;
  columns: ShownColumn[];
  hasCells: boolean;
  onChange: (condition: Condition) => void;
  onRaise?: () => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('builder');
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const hasRoom = useBuilderStore((s) => canBorrow(s.draft.display.style));
  // Nothing changes in the rule until somebody chooses the card.
  const [isPicking, setPicking] = useState(false);
  const patch = (change: Partial<Condition>) => onChange({ ...condition, ...change });
  const column = columns.find((c) => c.name === condition.col);
  const others = columns.filter((c) => c.name !== condition.col);
  const isNumber = column?.isNumber ?? true;
  const ops = RULE_OPS.filter((op) =>
    isNumber ? op !== 'contains' : !['>', '>=', '<', '<=', 'between'].includes(op),
  );
  const { kind, op = '=' } = condition;
  const isCard = condition.card !== undefined || isPicking;

  const chooseOp = (next: RuleOp) => {
    const { col, tone, label, value = isNumber ? 0 : '', valueCol, card, to } = condition;
    setPicking(false);
    onChange({
      col,
      kind: 'rule',
      op: next,
      tone,
      ...(label ? { label } : {}),
      ...(WITH_VALUE.has(next) ? (valueCol ? { valueCol } : card ? { card } : { value }) : {}),
      ...(next === 'between' ? { value: Number(value) || 0, to: to ?? 100 } : {}),
    });
  };

  return (
    <fieldset className="flex flex-col gap-3 rounded-md border border-border p-3">
      <legend className="sr-only">{name}</legend>
      <div className="flex items-center justify-between">
        <span aria-hidden className="text-xs font-medium text-muted-foreground">
          {name}
        </span>
        <span className="flex">
          {onRaise && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              aria-label={t('conditions.raise', { name })}
              title={t('conditions.raise', { name })}
              onClick={onRaise}
            >
              <ArrowUp aria-hidden className="h-4 w-4" />
            </Button>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            aria-label={t('conditions.remove', { name })}
            title={t('conditions.remove', { name })}
            onClick={onRemove}
          >
            <Trash2 aria-hidden className="h-4 w-4" />
          </Button>
        </span>
      </div>
      <ChoiceField
        label={t('conditions.column')}
        value={condition.col}
        onChange={(col) => {
          const next = columns.find((c) => c.name === col);
          if (next)
            onChange(next.isNumber === isNumber ? { ...condition, col } : begin(next, 'rule'));
        }}
        options={[
          ...(column ? [] : [{ value: condition.col, label: condition.col }]),
          ...columns.map((c) => ({ value: c.name, label: c.label })),
        ]}
      />
      {hasCells && isNumber && (
        <ChoiceField<Condition['kind']>
          label={t('conditions.kind')}
          value={kind}
          onChange={(next) => column && onChange(begin(column, next))}
          options={(['rule', 'scale', 'bar'] as const).map((value) => ({
            value,
            label: t(`conditions.kinds.${value}`),
          }))}
        />
      )}
      {kind === 'rule' && (
        <>
          <ChoiceField<RuleOp>
            label={t('conditions.op')}
            value={op}
            onChange={chooseOp}
            options={ops.map((value) => ({ value, label: t(`conditions.ops.${value}`) }))}
          />
          {WITH_VALUE.has(op) && (isNumber || others.length > 0) && (
            <ChoiceField
              label={t('conditions.than')}
              value={isCard ? CARD : (condition.valueCol ?? FIXED)}
              onChange={(from) => {
                setPicking(from === CARD);
                if (from === FIXED)
                  patch({ value: isNumber ? 0 : '', valueCol: undefined, card: undefined });
                else if (from !== CARD)
                  patch({ value: undefined, valueCol: from, card: undefined });
              }}
              options={[
                { value: FIXED, label: t('conditions.fixed') },
                ...others.map((c) => ({ value: c.name, label: c.label })),
                ...(isNumber && (isCard || hasRoom)
                  ? [{ value: CARD, label: t('goals.cardSource') }]
                  : []),
              ]}
            />
          )}
          {isCard && (
            <CardPicker
              value={condition.card}
              onChange={(card) => {
                setPicking(false);
                patch({ value: undefined, valueCol: undefined, card });
              }}
            />
          )}
          {(WITH_VALUE.has(op) || op === 'between') && !condition.valueCol && !isCard && (
            <div className="grid grid-cols-2 gap-2">
              {isNumber ? (
                <NumberField
                  label={t(op === 'between' ? 'conditions.from' : 'conditions.value')}
                  value={typeof condition.value === 'number' ? condition.value : undefined}
                  onChange={(value) => patch({ value: value ?? 0 })}
                  onBlur={endCoalesce}
                />
              ) : (
                <TextField
                  label={t('conditions.value')}
                  value={condition.value === undefined ? '' : String(condition.value)}
                  onChange={(value) => patch({ value: value ?? '' })}
                  onBlur={endCoalesce}
                />
              )}
              {op === 'between' && (
                <NumberField
                  label={t('conditions.to')}
                  value={condition.to}
                  onChange={(to) => patch({ to: to ?? 0 })}
                  onBlur={endCoalesce}
                />
              )}
            </div>
          )}
          <ChoiceField<Tone>
            label={t('conditions.tone')}
            value={condition.tone ?? 'neutral'}
            onChange={(tone) => patch({ tone })}
            options={TONES.map((value) => ({ value, label: t(`conditions.tones.${value}`) }))}
          />
          <TextField
            label={t('conditions.label')}
            hint={t('conditions.labelHint')}
            maxLength={60}
            value={condition.label}
            onChange={(label) => patch({ label })}
            onBlur={endCoalesce}
          />
        </>
      )}
      {kind !== 'rule' && (
        <ScaleRange
          value={condition}
          onChange={(change) => patch(change)}
          hasColors={kind === 'scale'}
        />
      )}
    </fieldset>
  );
}

type Range = Pick<Condition, 'scale' | 'min' | 'max' | 'middle' | 'invert'>;

/** What the ends of the colors mean, for the cells of a table and for the charts of colors. */
export function ScaleRange({
  value,
  onChange,
  hasColors = true,
}: {
  value: Range;
  onChange: (change: Range) => void;
  hasColors?: boolean;
}) {
  const { t } = useTranslation('builder');
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const isTwoSided = hasColors && value.scale === 'good_bad';
  return (
    <>
      {hasColors && (
        <ChoiceField<ScaleKind>
          label={t('scale.title')}
          value={value.scale ?? 'intensity'}
          onChange={(scale) =>
            onChange(
              scale === 'intensity' ? { scale, middle: undefined, invert: undefined } : { scale },
            )
          }
          options={(['intensity', 'good_bad'] as const).map((option) => ({
            value: option,
            label: t(`scale.kinds.${option}`),
          }))}
        />
      )}
      <div className="grid grid-cols-2 gap-2">
        <NumberField
          label={t('prefs.min')}
          placeholder={t('scale.auto')}
          value={value.min}
          onChange={(min) => onChange({ min })}
          onBlur={endCoalesce}
        />
        <NumberField
          label={t('prefs.max')}
          placeholder={t('scale.auto')}
          value={value.max}
          onChange={(max) => onChange({ max })}
          onBlur={endCoalesce}
        />
      </div>
      {isTwoSided && (
        <>
          <NumberField
            label={t('scale.middle')}
            hint={t('scale.middleHint')}
            placeholder={t('scale.auto')}
            value={value.middle}
            onChange={(middle) => onChange({ middle })}
            onBlur={endCoalesce}
          />
          <SwitchField
            label={t('scale.invert')}
            value={value.invert === true}
            onChange={(on) => onChange({ invert: on || undefined })}
          />
        </>
      )}
    </>
  );
}
