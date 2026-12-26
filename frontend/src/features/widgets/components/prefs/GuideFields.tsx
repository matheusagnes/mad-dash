/** What a chart is read against: goals, a trend line, the axes and the order of the labels. */
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { useDeferredValue, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useGoals } from '@/features/goals/api';
import type { Axes, Block } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { useBuilderStore } from '../../builder-store';
import { useWidget, useWidgets } from '../../queries';
import type { ShownColumn } from '../../lib/shown-columns';
import type { BlockType, GoalLine } from '../../types';
import { ChoiceField, NumberField, Section, SwitchField, TextField } from './fields';

const LINES: BlockType[] = ['bar', 'bars', 'line', 'area', 'combo', 'scatter'];
const GOALS: BlockType[] = [...LINES, 'kpis', 'trend', 'gauge', 'progress', 'table'];
const TRENDS: BlockType[] = ['bar', 'bars', 'line', 'area', 'combo', 'scatter'];
const ORDERED: BlockType[] = ['bar', 'donut', 'pie', 'funnel', 'progress', 'stages', 'waterfall'];
const FIXED = '__fixed';
const SET = '__set:';
const CARD = '__card';
/** engine/widget: how many goals may be the numbers of other cards. */
const MOST_BORROWED = 5;

/** A goal of the organization already says which number it is of. */
const sourceOf = (from: string, of?: string): GoalLine =>
  from === FIXED
    ? { value: 0, of }
    : from.startsWith(SET)
      ? { set: from.slice(SET.length) }
      : { col: from, of };

/** Another card, whose number is the goal. */
export function CardPicker({
  value,
  onChange,
}: {
  value?: string;
  onChange: (ulid: string, name: string) => void;
}) {
  const { t } = useTranslation('builder');
  const [search, setSearch] = useState('');
  const { data, isError } = useWidgets({ search: useDeferredValue(search), perPage: 20 });
  const { data: chosen } = useWidget(value);
  const found = (data?.widgets ?? []).filter(
    ({ ulid, unreadable }) => ulid !== value && !unreadable,
  );
  return (
    <>
      <TextField
        label={t('goals.cardSearch')}
        maxLength={100}
        value={search}
        onChange={(text) => setSearch(text ?? '')}
      />
      <ChoiceField
        label={t('goals.card')}
        hint={t(isError ? 'goals.cardFailed' : 'goals.cardHint')}
        value={value ?? ''}
        onChange={(ulid) =>
          ulid && onChange(ulid, found.find((card) => card.ulid === ulid)?.name ?? '')
        }
        options={[
          value
            ? { value, label: chosen?.name ?? t('goals.cardUnknown') }
            : { value: '', label: t('goals.cardNone') },
          ...found.map(({ ulid, name }) => ({ value: ulid, label: name })),
        ]}
      />
    </>
  );
}

export function GoalsEditor({ columns }: { columns: ShownColumn[] }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const type = useBuilderStore((s) => s.draft.display.type);
  const goals = useBuilderStore((s) => s.draft.display.style.goals) ?? [];
  const dataset = useBuilderStore((s) =>
    s.kind === 'model' && !s.draft.model.written?.steps ? s.draft.model.datasetUlid : null,
  );
  const hasPeriodGoal = useBuilderStore((s) => s.kind === 'model' && s.draft.model.goal);
  // Nothing changes in the goal until somebody chooses the card.
  const [picking, setPicking] = useState<number | null>(null);
  const isMade = useBuilderStore((s) => s.draft.display.style.mix !== undefined);
  const isShown = GOALS.includes(type) && !hasPeriodGoal && !isMade;
  const { data: allSets = [] } = useGoals(isShown && dataset !== null);
  if (!isShown) return null;

  const numbers = columns.filter((column) => column.isNumber);
  const sets = allSets.filter(
    (set) => set.dataset.ulid === dataset && numbers.some(({ name }) => name === set.metric),
  );
  const canBorrow = goals.filter((goal) => goal.card).length < MOST_BORROWED;
  const save = (next: GoalLine[], coalesce?: string) =>
    patchStyle({ goals: next.length ? next : undefined }, coalesce);
  // Each number of a scorecard, and each column of a table, may have its own.
  const hasMany = type === 'kpis' || type === 'table';
  const isSingle = ['gauge', 'progress', 'trend'].includes(type);

  return (
    <Section title={t('goals.title')} isUsed={goals.length > 0}>
      <p className="text-xs text-muted-foreground">
        {t(type === 'table' ? 'goals.tableHint' : 'goals.hint')}
      </p>
      {goals.map((goal, i) => {
        const change = (next: GoalLine) =>
          save(
            goals.map((other, j) => (j === i ? next : other)),
            `goals.${i}`,
          );
        const name = t('goals.nth', { n: i + 1 });
        const isCard = goal.card !== undefined || picking === i;
        return (
          <fieldset key={i} className="flex flex-col gap-3 rounded-md border border-border p-3">
            <legend className="sr-only">{name}</legend>
            <div className="flex items-center justify-between">
              <span aria-hidden className="text-xs font-medium text-muted-foreground">
                {name}
              </span>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                aria-label={t('goals.remove', { name })}
                title={t('goals.remove', { name })}
                onClick={() => {
                  setPicking(null);
                  save(goals.toSpliced(i, 1));
                }}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </div>
            {hasMany && numbers.length > 1 && !goal.set && (
              <ChoiceField
                label={t('goals.of')}
                value={goal.of ?? numbers[0].name}
                onChange={(of) => change({ ...goal, of })}
                options={numbers
                  .filter((c) => c.name !== goal.col)
                  .map((c) => ({ value: c.name, label: c.label }))}
              />
            )}
            <ChoiceField
              label={t('goals.from')}
              hint={
                isCard
                  ? undefined
                  : goal.set
                    ? t('goals.setHint')
                    : numbers.length > 1
                      ? t('goals.fromHint')
                      : undefined
              }
              value={isCard ? CARD : goal.set ? SET + goal.set : (goal.col ?? FIXED)}
              onChange={(from) => {
                setPicking(from === CARD ? i : null);
                if (from !== CARD) change({ label: goal.label, ...sourceOf(from, goal.of) });
              }}
              options={[
                { value: FIXED, label: t('goals.fixed') },
                ...(numbers.length > 1 ? numbers : [])
                  .filter((c) => c.name !== goal.of)
                  .map((c) => ({ value: c.name, label: c.label })),
                ...(isCard || canBorrow ? [{ value: CARD, label: t('goals.cardSource') }] : []),
                ...sets.map(({ ulid, name }) => ({
                  value: SET + ulid,
                  label: `${t('goals.sets')}: ${name}`,
                })),
                ...(goal.set && !sets.some(({ ulid }) => ulid === goal.set)
                  ? [{ value: SET + goal.set, label: t('goal.unknown') }]
                  : []),
              ]}
            />
            {isCard && (
              <CardPicker
                value={goal.card}
                onChange={(card) => {
                  setPicking(null);
                  change({ label: goal.label, of: goal.of, card });
                }}
              />
            )}
            {!isCard && goal.col === undefined && !goal.set && (
              <NumberField
                label={t('goals.value')}
                value={goal.value}
                onChange={(value) => change({ ...goal, value: value ?? 0 })}
                onBlur={endCoalesce}
              />
            )}
            <TextField
              label={t('goals.label')}
              maxLength={60}
              placeholder={t('goals.labelPlaceholder')}
              value={goal.label}
              onChange={(label) => change({ ...goal, label })}
              onBlur={endCoalesce}
            />
          </fieldset>
        );
      })}
      {(!isSingle || goals.length === 0) && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => save([...goals, { value: 100, label: t('goals.labelPlaceholder') }])}
        >
          <Plus aria-hidden className="h-4 w-4" />
          {t('goals.add')}
        </Button>
      )}
    </Section>
  );
}

export function GuideFields({ preview }: { preview: Block | null }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const type = useBuilderStore((s) => s.draft.display.type);
  const style = useBuilderStore((s) => s.draft.display.style);
  const axes = style.axes ?? {};
  const setAxes = (change: Partial<Axes>) => {
    const next = { ...axes, ...change };
    for (const key of Object.keys(next) as Array<keyof Axes>) {
      if (next[key] === undefined) delete next[key];
    }
    patchStyle({ axes: Object.keys(next).length ? next : undefined }, 'axes');
  };
  const isStacked = type === 'area' || style.stacked === true || style.percent === true;

  return (
    <>
      {(type === 'bars' || type === 'area') && (
        <SwitchField
          label={t('guides.percent')}
          hint={t('guides.percentHint')}
          value={style.percent === true}
          onChange={(on) =>
            patchStyle({
              percent: on || undefined,
              ...(on && axes.scale ? { axes: { ...axes, scale: undefined } } : {}),
            })
          }
        />
      )}
      {(type === 'line' || type === 'bars') && (
        <SwitchField
          label={t('guides.byYear')}
          hint={t('guides.byYearHint')}
          value={style.byYear === true}
          onChange={(on) => patchStyle({ byYear: on || undefined })}
        />
      )}
      {TRENDS.includes(type) && !style.percent && (
        <SwitchField
          label={t('guides.trendLine')}
          hint={t('guides.trendLineHint')}
          value={style.trendLine === true}
          onChange={(on) => patchStyle({ trendLine: on || undefined })}
        />
      )}
      {type === 'waterfall' && (
        <>
          <TextField
            label={t('guides.totalLabel')}
            maxLength={60}
            placeholder="Total"
            value={style.totalLabel}
            onChange={(totalLabel) => patchStyle({ totalLabel }, 'totalLabel')}
            onBlur={endCoalesce}
          />
          <SwitchField
            label={t('prefs.invert')}
            hint={t('prefs.invertHint')}
            value={style.invert === true}
            onChange={(on) => patchStyle({ invert: on || undefined })}
          />
        </>
      )}
      {ORDERED.includes(type) && <LabelOrder labels={labelsOf(preview)} />}
      {LINES.includes(type) && (
        <Section title={t('axes.title')} isUsed={style.axes !== undefined}>
          <TextField
            label={t('axes.x')}
            maxLength={60}
            value={axes.x}
            onChange={(x) => setAxes({ x })}
            onBlur={endCoalesce}
          />
          <TextField
            label={t('axes.y')}
            maxLength={60}
            value={axes.y}
            onChange={(y) => setAxes({ y })}
            onBlur={endCoalesce}
          />
          <div className="grid grid-cols-2 gap-2">
            <NumberField
              label={t('axes.min')}
              placeholder={t('scale.auto')}
              value={axes.min}
              onChange={(min) => setAxes({ min })}
              onBlur={endCoalesce}
            />
            <NumberField
              label={t('axes.max')}
              placeholder={t('scale.auto')}
              value={axes.max}
              onChange={(max) => setAxes({ max })}
              onBlur={endCoalesce}
            />
          </div>
          <NumberField
            label={t('axes.ticks')}
            min={2}
            max={20}
            step={1}
            placeholder={t('scale.auto')}
            value={axes.ticks}
            onChange={(ticks) => setAxes({ ticks })}
            onBlur={endCoalesce}
          />
          <SwitchField
            label={t('axes.zero')}
            hint={t('axes.zeroHint')}
            value={axes.zero !== false}
            onChange={(on) => setAxes({ zero: on ? undefined : false })}
          />
          {!isStacked && (
            <ChoiceField
              label={t('axes.scale')}
              hint={t(`axes.scaleHints.${axes.scale ?? 'even'}`)}
              value={axes.scale ?? 'even'}
              onChange={(scale) => setAxes({ scale: scale === 'even' ? undefined : scale })}
              options={(['even', 'power', 'log'] as const).map((value) => ({
                value,
                label: t(`axes.scales.${value}`),
              }))}
            />
          )}
        </Section>
      )}
    </>
  );
}

/** The labels as the preview has them: the order is of what is on the screen. */
function labelsOf(block: Block | null): string[] {
  switch (block?.type) {
    case 'bar':
    case 'donut':
    case 'pie':
      return block.data.map((item) => item.label);
    case 'funnel':
    case 'stages':
      return block.steps.map((step) => step.label);
    case 'waterfall':
      return block.steps.map((step) => step.label);
    case 'progress':
      return block.items.map((item) => item.label);
    default:
      return [];
  }
}

const MOST_ORDERED = 50;

function LabelOrder({ labels }: { labels: string[] }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const order = useBuilderStore((s) => s.draft.display.style.order);
  if (labels.length < 2 || labels.length > MOST_ORDERED) return null;
  const move = (from: number, to: number) => {
    const next = labels.toSpliced(from, 1).toSpliced(to, 0, labels[from]);
    patchStyle({ order: next });
  };
  return (
    <Section title={t('order.title')} isUsed={order !== undefined}>
      <ol className="flex flex-col gap-1">
        {labels.map((label, i) => (
          <li key={`${label}-${i}`} className="flex items-center justify-between gap-2 text-xs">
            <span className="truncate">{label || '—'}</span>
            <span className="flex shrink-0">
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                disabled={i === 0}
                aria-label={t('order.up', { label })}
                onClick={() => move(i, i - 1)}
              >
                <ArrowUp aria-hidden className="h-4 w-4" />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-7 w-7"
                disabled={i === labels.length - 1}
                aria-label={t('order.down', { label })}
                onClick={() => move(i, i + 1)}
              >
                <ArrowDown aria-hidden className="h-4 w-4" />
              </Button>
            </span>
          </li>
        ))}
      </ol>
      {order && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => patchStyle({ order: undefined })}
        >
          {t('order.reset')}
        </Button>
      )}
    </Section>
  );
}
