/** Another source next to the question: which one, what its rows have in common, and which stay. */
import { useMemo, useState } from 'react';
import { ArrowLeft, Boxes, ChartColumn, Plus, SquareFunction, Table2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useReadableDatasets } from '@/features/datasets/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { useWidgets } from '@/features/widgets/queries';
import {
  JOIN_TYPES,
  MATCH_OPS,
  type JoinMatch,
  type JoinType,
  type MatchOp,
  type QuestionJoin,
  type QuestionSource,
} from '@/features/widgets/types';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/shared/ui/command';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import type { SuggestedJoin } from '../api';
import { isExplorableTable } from '../lib/catalog';
import { joinName, sourceKey, type SourceField } from '../lib/stages';
import { useExploreSchema, useQuestionSource, useSuggestedJoins } from '../queries';
import { isColumnStep, isJoinStep, namedSource, stagesOf, type ExploreQuestion } from '../types';

const MAX_MATCHES = 5;

type Chosen = Pick<QuestionJoin, 'source' | 'on'> & { label: string; repeats?: boolean };

const nothing: JoinMatch = { left: '', op: '=', right: '' };

/** The table, the model or the saved question to join, with the ones that go together first. */
function SourceList({
  question,
  stage,
  dataSourceUlid,
  onPick,
}: {
  question: ExploreQuestion;
  stage: number;
  dataSourceUlid: string | null;
  onPick: (chosen: Chosen) => void;
}) {
  const { t } = useTranslation('explore');
  const { role } = useCurrentRole();
  const [search, setSearch] = useState('');
  const models = useReadableDatasets();
  const questions = useWidgets({ perPage: 100, search });
  // Whoever only reads does not know the tables.
  const schema = useExploreSchema(role !== null && role !== 'viewer' ? dataSourceUlid : null);
  const suggested = useSuggestedJoins(namedSource(question.source), dataSourceUlid);
  const suggestions = stage === 0 ? (suggested.data ?? []) : [];

  const item = (source: QuestionSource, label: string, suggestion?: SuggestedJoin) => {
    const Icon = source.model ? Boxes : source.widget ? ChartColumn : Table2;
    const key = `${suggestion ? 'suggested' : ''} ${sourceKey(source)} ${suggestion?.on.map(({ left }) => left).join() ?? ''}`;
    return (
      <CommandItem
        key={key}
        value={key}
        keywords={[label]}
        onSelect={() =>
          onPick({
            source,
            label,
            on: suggestion?.on ?? [nothing],
            repeats: suggestion?.repeats,
          })
        }
      >
        <Icon aria-hidden className="mr-2 h-4 w-4 shrink-0 text-muted-foreground" />
        <span className="truncate">{label}</span>
        {suggestion && (
          <span className="ml-auto truncate pl-2 text-xs text-muted-foreground">
            {suggestion.on.map(({ left }) => left).join(', ')}
          </span>
        )}
      </CommandItem>
    );
  };

  return (
    <Command
      className="rounded-md border border-border"
      filter={(_value, typed, words) =>
        words?.some((word) => word.toLowerCase().includes(typed.toLowerCase())) ? 1 : 0
      }
    >
      <CommandInput value={search} onValueChange={setSearch} placeholder={t('join.search')} />
      <CommandList className="max-h-72">
        <CommandEmpty>{t(models.isPending ? 'result.loading' : 'join.nothing')}</CommandEmpty>
        {suggestions.length > 0 && (
          <CommandGroup heading={t('join.suggested')}>
            {suggestions.map((one) => item(one.source, one.name, one))}
          </CommandGroup>
        )}
        <CommandGroup heading={t('source.models')}>
          {(models.data ?? [])
            .filter((model) => model.dataSource.ulid === dataSourceUlid)
            .map((model) => item({ model: model.ulid }, model.name))}
        </CommandGroup>
        <CommandGroup heading={t('source.questions')}>
          {(questions.data?.widgets ?? [])
            .filter((one) => one.dataSource?.ulid === dataSourceUlid && !one.unreadable)
            .filter((one) => one.kind !== 'pivot')
            .filter((one) => one.ulid !== question.widget)
            .map((one) => item({ widget: one.ulid }, one.name))}
        </CommandGroup>
        <CommandGroup heading={t('source.tables')}>
          {(schema.data?.schema.tables ?? [])
            .filter(isExplorableTable)
            .map((table) => item({ table: table.name }, table.name))}
        </CommandGroup>
      </CommandList>
    </Command>
  );
}

const WRITTEN = '*';

/** A field, or a formula over the fields. */
function Side({
  label,
  value,
  fields,
  onChange,
}: {
  label: string;
  value: string;
  fields: Array<Pick<SourceField, 'name' | 'label'>>;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation('explore');
  const [writes, setWrites] = useState(
    value !== '' && !fields.some((field) => field.name === value),
  );
  if (writes)
    return (
      <div className="flex min-w-0 items-center gap-1">
        <Input
          aria-label={label}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          placeholder={t('join.formula')}
          spellCheck={false}
          className="min-w-0 font-mono text-sm"
        />
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="shrink-0"
          aria-label={t('join.pickField')}
          onClick={() => {
            onChange('');
            setWrites(false);
          }}
        >
          <X aria-hidden className="h-4 w-4" />
        </Button>
      </div>
    );
  return (
    <Select
      value={value}
      onValueChange={(next) => {
        setWrites(next === WRITTEN);
        onChange(next === WRITTEN ? value : next);
      }}
    >
      <SelectTrigger aria-label={label} className="min-w-0">
        <SelectValue placeholder={t('join.pickField')} />
      </SelectTrigger>
      <SelectContent>
        {fields.map((field) => (
          <SelectItem key={field.name} value={field.name}>
            {field.label}
          </SelectItem>
        ))}
        <SelectItem value={WRITTEN}>
          <span className="flex items-center gap-2">
            <SquareFunction aria-hidden className="h-4 w-4" />
            {t('join.writeFormula')}
          </span>
        </SelectItem>
      </SelectContent>
    </Select>
  );
}

export function JoinForm({
  value,
  question,
  stage,
  catalog,
  dataSourceUlid,
  onSubmit,
}: {
  value?: QuestionJoin;
  /** With all of its steps. */
  question: ExploreQuestion;
  /** The step that joins. */
  stage: number;
  /** What the step can name. */
  catalog: CatalogItem[];
  dataSourceUlid: string | null;
  onSubmit: (join: QuestionJoin) => void;
}) {
  const { t } = useTranslation('explore');
  const { t: tErrors } = useTranslation('errors');
  const [chosen, setChosen] = useState<Chosen | null>(
    value ? { source: value.source, on: value.on, label: value.label ?? value.name } : null,
  );
  const [type, setType] = useState<JoinType>(value?.type ?? 'left');
  const described = useQuestionSource(chosen?.source ?? null, dataSourceUlid);

  /** What is there when this join is made: no column of the step, and no join after it. */
  const left = useMemo(() => {
    const steps = stagesOf(question.steps)[stage] ?? [];
    const names = steps.filter(isJoinStep).map(({ join }) => join.name);
    const later = value ? names.slice(names.indexOf(value.name)) : [];
    const columns = steps.filter(isColumnStep).map(({ column }) => column.name);
    return catalog.filter(
      (item) =>
        item.kind === 'field' && !later.includes(item.origin) && !columns.includes(item.name),
    );
  }, [catalog, question.steps, stage, value]);

  if (chosen === null)
    return (
      <>
        <p className="text-sm text-muted-foreground">{t('join.hint')}</p>
        <SourceList
          question={question}
          stage={stage}
          dataSourceUlid={dataSourceUlid}
          onPick={setChosen}
        />
      </>
    );

  const change = (at: number, patch: Partial<JoinMatch>) =>
    setChosen({
      ...chosen,
      on: chosen.on.map((match, i) => (i === at ? { ...match, ...patch } : match)),
    });
  const complete =
    chosen.label.trim() !== '' &&
    chosen.on.every((match) => match.left.trim() !== '' && match.right.trim() !== '');

  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!complete) return;
        const label = chosen.label.trim();
        onSubmit({
          // What the later steps call its fields stays when only the label changes.
          name: value?.name ?? joinName(label, question.steps),
          label,
          type,
          source: chosen.source,
          on: chosen.on,
        });
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="explore-join-label">{t('join.label')}</Label>
        <div className="flex items-center gap-1">
          {!value && (
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="shrink-0"
              aria-label={t('join.other')}
              onClick={() => setChosen(null)}
            >
              <ArrowLeft aria-hidden className="h-4 w-4" />
            </Button>
          )}
          <Input
            id="explore-join-label"
            maxLength={100}
            value={chosen.label}
            onChange={(event) => setChosen({ ...chosen, label: event.target.value })}
          />
        </div>
      </div>

      {described.isPending && <Skeleton className="h-20" aria-label={t('result.loading')} />}
      {described.isError && (
        <p role="alert" className="text-sm text-destructive">
          {described.error instanceof ApiError
            ? tErrors(errorKey(described.error), { defaultValue: described.error.message })
            : tErrors('http.unexpected')}
        </p>
      )}
      {described.data && (
        <>
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1.5 text-sm font-medium">{t('join.on')}</legend>
            {chosen.on.map((match, at) => (
              <div
                // The conditions have no identity but their place, and the source.
                key={`${sourceKey(chosen.source)} ${at}/${chosen.on.length}`}
                className="grid grid-cols-[minmax(0,1fr)_4.25rem_minmax(0,1fr)_auto] items-center gap-1"
              >
                <Side
                  label={t('join.left', { n: at + 1 })}
                  value={match.left}
                  fields={left}
                  onChange={(next) => change(at, { left: next })}
                />
                <Select
                  value={match.op}
                  onValueChange={(next) => change(at, { op: next as MatchOp })}
                >
                  <SelectTrigger aria-label={t('join.op', { n: at + 1 })}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {MATCH_OPS.map((op) => (
                      <SelectItem key={op} value={op}>
                        {op.replace('!=', '≠').replace('<=', '≤').replace('>=', '≥')}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Side
                  label={t('join.right', { n: at + 1, source: chosen.label })}
                  value={match.right}
                  fields={described.data.fields}
                  onChange={(next) => change(at, { right: next })}
                />
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  disabled={chosen.on.length === 1}
                  aria-label={t('join.removeMatch', { n: at + 1 })}
                  onClick={() => setChosen({ ...chosen, on: chosen.on.filter((_, i) => i !== at) })}
                >
                  <X aria-hidden className="h-4 w-4" />
                </Button>
              </div>
            ))}
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="self-start"
              disabled={chosen.on.length >= MAX_MATCHES}
              onClick={() => setChosen({ ...chosen, on: [...chosen.on, nothing] })}
            >
              <Plus aria-hidden className="h-4 w-4" />
              {t('join.addMatch')}
            </Button>
          </fieldset>

          <div className="flex flex-col gap-1.5">
            <Label>{t('join.type')}</Label>
            <Select value={type} onValueChange={(next) => setType(next as JoinType)}>
              <SelectTrigger aria-label={t('join.type')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {JOIN_TYPES.map((option) => (
                  <SelectItem key={option} value={option}>
                    {t(`join.types.${option}`, { source: chosen.label })}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {chosen.repeats && (
            <p className="text-xs text-muted-foreground">
              {t('join.repeats', { source: chosen.label })}
            </p>
          )}
        </>
      )}

      <Button type="submit" size="sm" disabled={!complete || !described.data}>
        {t('steps.apply')}
      </Button>
    </form>
  );
}
