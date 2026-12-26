/**
 * What you can do next: filter → column → group → summarize → calculate → sort → limit, and
 * then ask again about the answer.
 *
 * Each adder is a popover that commits ONE step and closes. Nothing here
 * edits an existing step (that lives in the trail) and nothing commits a
 * half-filled row: an incomplete step would only produce a query the server
 * has to refuse.
 */
import { useState, type KeyboardEventHandler } from 'react';
import {
  ArrowDownUp,
  Filter,
  Layers,
  Combine,
  ListFilter,
  Percent,
  Sigma,
  SquareFunction,
  Waypoints,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { NamedMetric } from '@/features/datasets/types';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import {
  MODEL_FILTER_OP_KEYS,
  isTemporal,
  opsForFieldType,
} from '@/features/widgets/lib/model-fields';
import { CalculationForm } from '@/features/widgets/components/calculations/CalculationForm';
import { DateFilterValue } from '@/features/widgets/components/DateFilterValue';
import { FilterTargets, SEGMENT } from '@/features/widgets/components/FilterTargets';
import { GroupingField } from '@/features/widgets/components/GroupingField';
import { groupingOf, type Grouping } from '@/features/widgets/lib/grouping';
import type { ModelFilterOp } from '@/features/widgets/types';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';
import { useExploreStore } from '../store';
import {
  EXPLORE_ROW_CAP,
  declaredRefs,
  canGoOn,
  isTogether,
  questionContext,
  summarized,
} from '../lib/question-spec';
import { fieldTypeOf } from '../lib/catalog';
import { ColumnForm } from './ColumnForm';
import { JoinForm } from './JoinForm';
import { MeasureForm } from './MeasureForm';
import { SummaryForm } from './SummaryForm';
import { sortedBy } from './StepTrail';
import { isJoinStep, stagesOf, type ExploreQuestion } from '../types';

/** As many as the server takes after the first one (engine/sqlgen). */
const MAX_NEXT = 5;
const MAX_JOINS = 5;

interface AdderProps {
  /** With the steps of one question of the chain only. */
  question: ExploreQuestion;
  catalog: CatalogItem[];
}

function AdderPopover({
  icon: Icon,
  label,
  disabled,
  children,
  open,
  onOpenChange,
  wide,
  onKeyDownCapture,
}: {
  icon: typeof Filter;
  label: string;
  disabled?: boolean;
  children: React.ReactNode;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  wide?: boolean;
  onKeyDownCapture?: KeyboardEventHandler;
}) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>
        <Button type="button" size="sm" variant="outline" disabled={disabled}>
          <Icon aria-hidden className="h-4 w-4" />
          {label}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        aria-label={label}
        onKeyDownCapture={onKeyDownCapture}
        className={cn(
          'flex max-h-[min(36rem,var(--radix-popover-content-available-height))] flex-col gap-3 overflow-y-auto',
          wide ? 'w-[min(92vw,26rem)]' : 'w-72',
        )}
        align="start"
      >
        {children}
      </PopoverContent>
    </Popover>
  );
}

function FilterAdder({ question, catalog }: AdderProps) {
  const { t } = useTranslation('explore');
  const { t: tb } = useTranslation('builder');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  /** The name of a field, or of a segment after its prefix. */
  const [target, setTarget] = useState('');
  const [op, setOp] = useState<ModelFilterOp>('=');
  const [value, setValue] = useState('');
  const [value2, setValue2] = useState('');

  const fields = catalog.filter((item) => item.kind === 'field');
  const segments = catalog.filter((item) => item.kind === 'segment');
  const segment = target.startsWith(SEGMENT) ? target.slice(SEGMENT.length) : null;
  const field = segment === null ? target : '';
  /** What the question summarizes, whose numbers exist only after it is grouped. */
  const used = new Set(summarized(question.steps));
  const metrics = catalog.filter((item) => item.kind === 'metric' && used.has(item.name));
  const opsOf = (name: string) =>
    opsForFieldType(fieldTypeOf(catalog, name)).filter(
      (one) => one !== 'is_null' || !used.has(name),
    );
  const fieldType = fieldTypeOf(catalog, field);
  const ops = opsOf(field);
  const needsValue = segment === null && op !== 'is_null';
  const temporal = isTemporal(fieldType);
  const complete =
    segment !== null ||
    (field !== '' &&
      (!needsValue || value.trim() !== '') &&
      (op !== 'between' || value2.trim() !== ''));

  const reset = () => {
    setTarget('');
    setOp('=');
    setValue('');
    setValue2('');
  };

  return (
    <AdderPopover
      icon={Filter}
      label={t('steps.addFilter')}
      disabled={fields.length === 0}
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) reset();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label>{tb('modelFilters.field')}</Label>
        <Select
          value={target}
          onValueChange={(next) => {
            setTarget(next);
            setValue('');
            setValue2('');
            setOp(used.has(next) ? '>' : (opsOf(next)[0] ?? '='));
          }}
        >
          <SelectTrigger aria-label={tb('modelFilters.field')}>
            <SelectValue placeholder={tb('modelFilters.pickField')} />
          </SelectTrigger>
          <SelectContent>
            <FilterTargets fields={fields} segments={segments} />
            {metrics.length > 0 && (
              <SelectGroup>
                <SelectLabel>{t('steps.filterAfter')}</SelectLabel>
                {metrics.map((item) => (
                  <SelectItem key={item.name} value={item.name}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            )}
          </SelectContent>
        </Select>
      </div>

      {segment === null && (
        <div className="flex flex-col gap-1.5">
          <Label>{tb('modelFilters.op')}</Label>
          <Select value={op} onValueChange={(next) => setOp(next as ModelFilterOp)}>
            <SelectTrigger aria-label={tb('modelFilters.op')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ops.map((entry) => (
                <SelectItem key={entry} value={entry}>
                  {tb(`modelFilters.ops.${MODEL_FILTER_OP_KEYS[entry]}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {needsValue && temporal && (
        <div className="flex flex-col gap-1.5">
          <Label>{tb('modelFilters.value')}</Label>
          <DateFilterValue
            op={op}
            value={value}
            value2={value2}
            label={tb('modelFilters.value')}
            onChange={(condition) => {
              setOp(condition.op);
              setValue(condition.value);
              setValue2(condition.value2);
            }}
          />
        </div>
      )}
      {needsValue && !temporal && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="explore-filter-value">
            {op === 'between' ? tb('modelFilters.valueFrom') : tb('modelFilters.value')}
          </Label>
          <Input
            id="explore-filter-value"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder={op === 'in' ? tb('modelFilters.valueList') : ''}
          />
        </div>
      )}
      {needsValue && op === 'between' && !temporal && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="explore-filter-value2">{tb('modelFilters.valueTo')}</Label>
          <Input
            id="explore-filter-value2"
            value={value2}
            onChange={(e) => setValue2(e.target.value)}
          />
        </div>
      )}

      <Button
        type="button"
        size="sm"
        disabled={!complete}
        onClick={() => {
          addStep(
            segment === null
              ? { kind: 'filter', field, fieldType, op, value, value2 }
              : { kind: 'segment', segment },
          );
          setOpen(false);
          reset();
        }}
      >
        {t('steps.apply')}
      </Button>
    </AdderPopover>
  );
}

function GroupAdder({ question, catalog }: AdderProps) {
  const { t } = useTranslation('explore');
  const { t: tb } = useTranslation('builder');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  const [field, setField] = useState('');
  const [grouping, setGrouping] = useState<Grouping>({});

  const grouped = new Set(
    question.steps.filter((step) => step.kind === 'group').map((step) => step.field),
  );
  const fields = catalog.filter((item) => item.kind === 'field' && !grouped.has(item.name));
  const type = field === '' ? undefined : fieldTypeOf(catalog, field);

  return (
    <AdderPopover
      icon={Layers}
      label={t('steps.addGroup')}
      disabled={fields.length === 0}
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) {
          setField('');
          setGrouping({});
        }
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label>{t('steps.groupField')}</Label>
        <Select
          value={field}
          onValueChange={(next) => {
            setField(next);
            setGrouping({});
          }}
        >
          <SelectTrigger aria-label={t('steps.groupField')}>
            <SelectValue placeholder={tb('modelFilters.pickField')} />
          </SelectTrigger>
          <SelectContent>
            {fields.map((item) => (
              <SelectItem key={item.name} value={item.name}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <GroupingField type={type} value={grouping} onChange={setGrouping} />

      <Button
        type="button"
        size="sm"
        disabled={field === ''}
        onClick={() => {
          addStep({
            kind: 'group',
            field,
            ...groupingOf(grouping),
          });
          setOpen(false);
          setField('');
          setGrouping({});
        }}
      >
        {t('steps.apply')}
      </Button>
    </AdderPopover>
  );
}

function ColumnAdder({ catalog }: Pick<AdderProps, 'catalog'>) {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);

  return (
    <AdderPopover
      icon={SquareFunction}
      label={t('steps.addColumn')}
      open={open}
      onOpenChange={setOpen}
      wide
    >
      <ColumnForm
        catalog={catalog}
        onSubmit={(column) => {
          addStep({ kind: 'column', column });
          setOpen(false);
        }}
      />
    </AdderPopover>
  );
}

function JoinAdder({
  question,
  stage,
  catalog,
  dataSourceUlid,
}: {
  /** With all of its steps. */
  question: ExploreQuestion;
  stage: number;
  /** What the step can name before the join. */
  catalog: CatalogItem[];
  dataSourceUlid: string | null;
}) {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  const joins = stagesOf(question.steps)[stage].filter(isJoinStep).length;

  return (
    <AdderPopover
      icon={Combine}
      label={t('steps.addJoin')}
      disabled={catalog.length === 0 || dataSourceUlid === null || joins >= MAX_JOINS}
      open={open}
      onOpenChange={setOpen}
      wide
    >
      <JoinForm
        question={question}
        stage={stage}
        catalog={catalog}
        dataSourceUlid={dataSourceUlid}
        onSubmit={(join) => {
          addStep({ kind: 'join', join });
          setOpen(false);
        }}
      />
    </AdderPopover>
  );
}

/** A metric of the source, or another one that is made here, with a form or with a formula. */
const WRITTEN = '*';
const FORMULA = '=';

function AggregateAdder({ question, catalog }: AdderProps) {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  const [metric, setMetric] = useState('');

  const used = new Set(summarized(question.steps));
  const metrics = catalog.filter((item) => item.kind === 'metric' && !used.has(item.name));
  const formula = metric === FORMULA;
  const writes = !formula && (metric === WRITTEN || metrics.length === 0);
  const add = (measure: NamedMetric) => {
    addStep({ kind: 'measure', measure });
    setOpen(false);
    setMetric('');
  };

  return (
    <AdderPopover
      icon={Sigma}
      label={t('steps.addAggregate')}
      disabled={catalog.length === 0}
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setMetric('');
      }}
      wide={formula}
      onKeyDownCapture={(event) => {
        // As in a spreadsheet, in any part of the panel but the fields to write in.
        if (event.key !== '=' || (event.target as HTMLElement).closest('input, textarea')) return;
        event.preventDefault();
        event.stopPropagation();
        setMetric(FORMULA);
      }}
    >
      {(metrics.length > 0 || formula) && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('steps.metric')}</Label>
          <Select value={metric} onValueChange={setMetric}>
            <SelectTrigger aria-label={t('steps.metric')}>
              <SelectValue placeholder={t('steps.pickMetric')} />
            </SelectTrigger>
            <SelectContent>
              {metrics.map((item) => (
                <SelectItem key={item.name} value={item.name}>
                  {item.label}
                </SelectItem>
              ))}
              <SelectItem value={WRITTEN}>{t('measure.other')}</SelectItem>
              <SelectItem value={FORMULA}>{t('measure.formula')}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      )}
      {formula && <SummaryForm catalog={catalog} onSubmit={add} />}
      {writes && (
        <>
          <MeasureForm catalog={catalog} onSubmit={add} />
          {metrics.length === 0 && (
            <Button type="button" size="sm" variant="ghost" onClick={() => setMetric(FORMULA)}>
              {t('measure.formula')}
            </Button>
          )}
        </>
      )}
      {!formula && !writes && (
        <Button
          type="button"
          size="sm"
          disabled={metric === ''}
          onClick={() => {
            addStep({ kind: 'aggregate', metric });
            setOpen(false);
            setMetric('');
          }}
        >
          {t('steps.apply')}
        </Button>
      )}
    </AdderPopover>
  );
}

function CalculationAdder({ question, catalog }: AdderProps) {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  const context = questionContext(question, catalog);

  return (
    <AdderPopover
      icon={Percent}
      label={t('steps.addCalculation')}
      disabled={context.metrics.length === 0}
      open={open}
      onOpenChange={setOpen}
    >
      <CalculationForm
        context={context}
        onSubmit={(calculation) => {
          addStep({ kind: 'calculate', calculation });
          setOpen(false);
        }}
      />
    </AdderPopover>
  );
}

function SortAdder({ question, catalog, given }: AdderProps & { given: boolean }) {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  const [ref, setRef] = useState('');
  const [dir, setDir] = useState<'asc' | 'desc'>('desc');

  // A step that only passes its columns on is sorted by any of them.
  const refs = isTogether(question.steps)
    ? declaredRefs(question.steps)
    : given
      ? catalog.filter((item) => item.kind === 'field').map((item) => item.name)
      : [];

  return (
    <AdderPopover
      icon={ArrowDownUp}
      label={t('steps.addSort')}
      disabled={refs.length === 0}
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setRef('');
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label>{t('steps.sortRef')}</Label>
        <Select value={ref} onValueChange={setRef}>
          <SelectTrigger aria-label={t('steps.sortRef')}>
            <SelectValue placeholder={t('steps.pickRef')} />
          </SelectTrigger>
          <SelectContent>
            {refs.map((entry) => (
              <SelectItem key={entry} value={entry}>
                {sortedBy(entry, question.steps, catalog)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label>{t('steps.sortDir')}</Label>
        <Select value={dir} onValueChange={(next) => setDir(next as 'asc' | 'desc')}>
          <SelectTrigger aria-label={t('steps.sortDir')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="desc">{t('steps.desc')}</SelectItem>
            <SelectItem value="asc">{t('steps.asc')}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <Button
        type="button"
        size="sm"
        disabled={ref === ''}
        onClick={() => {
          addStep({ kind: 'sort', ref, dir });
          setOpen(false);
          setRef('');
        }}
      >
        {t('steps.apply')}
      </Button>
    </AdderPopover>
  );
}

function LimitAdder() {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const [open, setOpen] = useState(false);
  const [text, setText] = useState('10');

  const n = Number(text);
  const valid = Number.isFinite(n) && n >= 1;

  return (
    <AdderPopover icon={ListFilter} label={t('steps.addLimit')} open={open} onOpenChange={setOpen}>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="explore-limit">{t('steps.limitRows', { cap: EXPLORE_ROW_CAP })}</Label>
        <Input
          id="explore-limit"
          inputMode="numeric"
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      </div>
      <Button
        type="button"
        size="sm"
        disabled={!valid}
        onClick={() => {
          addStep({ kind: 'limit', n: Math.trunc(n) });
          setOpen(false);
        }}
      >
        {t('steps.apply')}
      </Button>
    </AdderPopover>
  );
}

/** Starts another question, about the answer to the one on the screen. */
function NextAdder({ question }: { question: ExploreQuestion }) {
  const { t } = useTranslation('explore');
  const addStep = useExploreStore((s) => s.addStep);
  const stages = stagesOf(question.steps);
  const first = canGoOn(question);
  const ready = first && stages[stages.length - 1].length > 0 && stages.length <= MAX_NEXT;

  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={!ready}
      title={t(first ? 'stage.nextHint' : 'stage.nextNeeds')}
      onClick={() => addStep({ kind: 'next' })}
    >
      <Waypoints aria-hidden className="h-4 w-4" />
      {t('stage.next')}
    </Button>
  );
}

/** They are for the chosen question of the chain, which is the last one until somebody says. */
export function StepAdders({
  question,
  catalogs,
  dataSourceUlid,
}: {
  question: ExploreQuestion;
  /** What each question of the chain can name. */
  catalogs: CatalogItem[][];
  dataSourceUlid: string | null;
}) {
  const chosen = useExploreStore((s) => s.stage);
  const stages = stagesOf(question.steps);
  const at = Math.min(chosen ?? stages.length - 1, stages.length - 1);
  const one = { ...question, steps: stages[at] };
  const names = catalogs[at];
  return (
    <div className="flex flex-wrap items-center gap-2">
      <JoinAdder question={question} stage={at} catalog={names} dataSourceUlid={dataSourceUlid} />
      <FilterAdder question={one} catalog={names} />
      <ColumnAdder catalog={names} />
      <GroupAdder question={one} catalog={names} />
      <AggregateAdder question={one} catalog={names} />
      {at === stages.length - 1 && <CalculationAdder question={one} catalog={names} />}
      <SortAdder
        question={one}
        catalog={names}
        given={at > 0 || question.source.kind === 'question'}
      />
      <LimitAdder />
      <NextAdder question={question} />
    </div>
  );
}
