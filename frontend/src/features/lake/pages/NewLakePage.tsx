/**
 * /lake/new: five short questions, each one with an answer already chosen. Nothing is copied before
 * the last button.
 */
import { useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, Check, Loader2, Plus, Upload } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import {
  useDatasources,
  useDatasourceSchema,
  useTestConnection,
} from '@/features/datasources/queries';
import type { DataSource, SchemaTable } from '@/features/datasources/types';
import { useCurrentRole } from '@/features/organizations/queries';
import { useCurrentOrganization } from '@/features/settings/queries';
import { CsvUploadDialog } from '@/features/uploads/components/CsvUploadDialog';
import { cn } from '@/lib/cn';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { lakeApi } from '../api';
import { CheckFields, WhenItFails } from '../components/CheckFields';
import { ColumnChoices } from '../components/ColumnChoices';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { ModeFields } from '../components/ModeFields';
import { PaceFields } from '../components/PaceFields';
import { RhythmFields } from '../components/RhythmFields';
import { WhatIsMissing } from '../components/WhatIsMissing';
import { bytesOf, copiedOf, draftOf, isSuggested, LARGE, wishOf, type Draft } from '../lib/draft';
import { useSay } from '../lib/say';
import { canCopyFrom } from '../lib/sources';
import { lakeKeys, useCreateTable, useLake, useLakeTables, usePace } from '../queries';
import type { Pace, Rhythm } from '../types';

const STEPS = ['origin', 'tables', 'rhythm', 'checks', 'review'] as const;
type Drafts = Record<string, Draft>;

export function NewLakePage() {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const lake = useLake();
  const organization = useCurrentOrganization();
  const timezone = organization.data?.timezone ?? 'America/Sao_Paulo';
  const [step, setStep] = useState(0);
  const [source, setSource] = useState<DataSource | null>(null);
  const [drafts, setDrafts] = useState<Drafts>({});
  const [rhythm, setRhythm] = useState<Rhythm | null | undefined>(undefined);
  const [pace, setPace] = useState<Pace | null>(null);
  const [holds, setHolds] = useState(true);
  const known = usePace(source?.ulid ?? '');
  const test = useTestConnection(source?.ulid ?? '');
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);

  // Whoever does not see the page change hears which question this is.
  useEffect(() => {
    if (moved.current) heading.current?.focus();
    moved.current = true;
  }, [step]);

  if (lake.isPending) return <Skeleton className="mx-auto h-72 w-full max-w-3xl" />;
  if (lake.isError) return <ErrorBox error={lake.error} retry={lake.refetch} />;
  if (!lake.data.enabled || !lake.data.working) {
    return (
      <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
        <h1 className="text-xl font-semibold text-foreground">{t('new.title')}</h1>
        <WhatIsMissing state={lake.data} isAdmin={isAdmin} />
      </div>
    );
  }

  const names = Object.keys(drafts);
  const chosen: Rhythm | null =
    rhythm === undefined
      ? { kind: 'daily', hour: 6, weekday: null, monthday: null, timezone }
      : rhythm;
  const limits = pace ?? known.data ?? { rowsPerSecond: 0, maxBytes: 0, hours: null };
  const ready = [
    source !== null,
    names.length > 0 && names.every((name) => copiedOf(drafts[name]).length > 0),
    limits.hours === null || limits.hours.from !== limits.hours.to,
    true,
  ];
  const change = (name: string) => (draft: Draft) =>
    setDrafts((current) => ({ ...current, [name]: draft }));
  const forward = async () => {
    if (step === 0) {
      const answer = await test.mutateAsync().catch(() => null);
      if (!answer?.ok) return;
    }
    setStep(step + 1);
  };

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <header className="flex items-center gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to="/lake">
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <h1 className="text-xl font-semibold text-foreground">{t('new.title')}</h1>
      </header>
      <ol aria-label={t('new.steps')} className="flex flex-wrap gap-x-4 gap-y-2 text-xs">
        {STEPS.map((name, at) => (
          <li
            key={name}
            aria-current={at === step ? 'step' : undefined}
            className={cn(
              'flex items-center gap-1.5',
              at === step ? 'font-semibold text-foreground' : 'text-muted-foreground',
            )}
          >
            <span
              className={cn(
                'flex h-5 w-5 items-center justify-center rounded-full border border-border tabular-nums',
                at === step && 'border-primary bg-primary text-primary-foreground',
              )}
            >
              {at < step ? <Check aria-hidden className="h-3 w-3" /> : at + 1}
            </span>
            {t(`new.names.${name}`)}
          </li>
        ))}
      </ol>
      <h2
        ref={heading}
        tabIndex={-1}
        className="text-base font-semibold text-foreground focus:outline-none"
      >
        {t(`new.questions.${STEPS[step]}`)}
      </h2>

      {step === 0 && (
        <Origin
          source={source}
          onChange={(picked) => {
            if (picked.ulid !== source?.ulid) {
              setDrafts({});
              setPace(null);
            }
            test.reset();
            setSource(picked);
          }}
        />
      )}
      {step === 0 && source && (test.isError || test.data?.ok === false) && (
        <Refused
          source={source}
          error={test.error}
          reason={test.data?.steps.find((one) => !one.ok)?.reason}
        />
      )}
      {step === 1 && source && (
        <Tables source={source} drafts={drafts} isAdmin={isAdmin} setDrafts={setDrafts} />
      )}
      {step === 2 && source && (
        <>
          <RhythmFields
            value={chosen}
            shortest={lake.data.shortestMinutes}
            timezone={timezone}
            onChange={setRhythm}
          />
          <PerTable
            drafts={drafts}
            source={source}
            render={(name, table) => (
              <ModeFields
                id={`mode-${name}`}
                draft={drafts[name]}
                table={table}
                onChange={change(name)}
              />
            )}
          />
          {known.isSuccess && (
            <PaceFields
              value={limits}
              timezone={timezone}
              charges={Object.values(drafts).some((draft) => draft.charge !== null)}
              onChange={setPace}
            />
          )}
        </>
      )}
      {step === 3 && source && (
        <>
          <PerTable
            drafts={drafts}
            source={source}
            render={(name) => (
              <CheckFields id={`checks-${name}`} draft={drafts[name]} onChange={change(name)} />
            )}
          />
          <WhenItFails holds={holds} onChange={setHolds} />
        </>
      )}
      {step === 4 && source && (
        <Review
          source={source}
          drafts={Object.fromEntries(names.map((name) => [name, { ...drafts[name], holds }]))}
          rhythm={chosen}
          pace={limits}
          savePace={pace !== null}
          back={() => setStep(3)}
        />
      )}

      {step < 4 && (
        <div className="flex flex-wrap justify-between gap-2">
          <Button variant="outline" disabled={step === 0} onClick={() => setStep(step - 1)}>
            {tCommon('back')}
          </Button>
          <Button disabled={!ready[step] || test.isPending} onClick={() => void forward()}>
            {test.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
            {t(test.isPending ? 'new.testing' : 'new.next')}
          </Button>
        </div>
      )}
    </div>
  );
}

function Origin({
  source,
  onChange,
}: {
  source: DataSource | null;
  onChange: (source: DataSource) => void;
}) {
  const { t } = useTranslation('lake');
  const { t: tConnections } = useTranslation('connections');
  const sources = useDatasources();
  const [uploading, setUploading] = useState(false);
  const all = sources.data ?? [];
  const known = all.filter(canCopyFrom);
  const others = all.filter((one) => !canCopyFrom(one) && one.engine !== 'lake');

  return (
    <div className="flex flex-col gap-4">
      {sources.isPending && <Skeleton className="h-24" />}
      {sources.isError && <ErrorBox error={sources.error} retry={sources.refetch} />}
      {sources.isSuccess && known.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('empty.nothing')}</p>
      )}
      {known.length > 0 && (
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">{t('new.questions.origin')}</legend>
          {known.map((one) => (
            <label
              key={one.ulid}
              className="flex cursor-pointer flex-wrap items-center gap-3 rounded-lg border border-border p-3 text-sm focus-within:ring-2 focus-within:ring-ring has-[:checked]:border-primary"
            >
              <input
                type="radio"
                name="lake-origin"
                className="h-4 w-4 accent-primary dark:[color-scheme:dark]"
                checked={source?.ulid === one.ulid}
                onChange={() => onChange(one)}
              />
              <span className="min-w-0 break-words font-medium">{one.name}</span>
              <Badge variant="outline">{tConnections(`engines.${one.engine}`)}</Badge>
              <span className="ml-auto text-xs text-muted-foreground">
                {tConnections(`status.${one.status}`, {
                  defaultValue: tConnections('status.unknown'),
                })}
              </span>
            </label>
          ))}
        </fieldset>
      )}
      {others.length > 0 && (
        <p className="text-xs text-muted-foreground">
          {t('new.others', { names: others.map((one) => one.name).join(', ') })}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button asChild variant="outline" size="sm">
          <Link to="/connections/new">
            <Plus aria-hidden className="h-4 w-4" />
            {t('empty.connect')}
          </Link>
        </Button>
        <Button variant="outline" size="sm" onClick={() => setUploading(true)}>
          <Upload aria-hidden className="h-4 w-4" />
          {t('empty.upload')}
        </Button>
      </div>
      {uploading && <CsvUploadDialog open onOpenChange={setUploading} />}
    </div>
  );
}

/** The database did not let us in. */
function Refused({
  source,
  error,
  reason,
}: {
  source: DataSource;
  error: unknown;
  reason: string | undefined;
}) {
  const { t } = useTranslation('lake');
  const { t: tConnections } = useTranslation('connections');
  const problem = useProblem();
  return (
    <div
      role="alert"
      className="flex flex-col items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm"
    >
      <p className="font-medium">{t('new.refused', { name: source.name })}</p>
      <p className="text-muted-foreground">
        {error
          ? problem(error)
          : tConnections(`testReasons.${reason}`, { defaultValue: t('new.refusedOther') })}
      </p>
      <Button asChild size="sm" variant="outline">
        <Link to={`/connections/${source.ulid}`}>{t('new.fix')}</Link>
      </Button>
    </div>
  );
}

const FEW = 50;

const without = <T,>(all: Record<string, T>, name: string) =>
  Object.fromEntries(Object.entries(all).filter(([one]) => one !== name));

function Tables({
  source,
  drafts,
  isAdmin,
  setDrafts,
}: {
  source: DataSource;
  drafts: Drafts;
  isAdmin: boolean;
  setDrafts: (change: (drafts: Drafts) => Drafts) => void;
}) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const problem = useProblem();
  const client = useQueryClient();
  const schema = useDatasourceSchema(source.ulid);
  const copied = useLakeTables();
  const [search, setSearch] = useState('');
  const [reading, setReading] = useState<string[]>([]);
  const [failures, setFailures] = useState<Record<string, unknown>>({});

  if (schema.isPending) return <Skeleton className="h-64" />;
  if (schema.isError) return <ErrorBox error={schema.error} retry={schema.refetch} />;

  const mine = new Map(
    (copied.data ?? [])
      .filter((table) => table.dataSourceUlid === source.ulid)
      .map((table) => [table.sourceTable, table.ulid]),
  );
  const tables = schema.data.schema.tables;
  const free = tables.filter((table) => !mine.has(table.name));
  const suggested = free.filter(isSuggested).slice(0, 8);
  const found = tables.filter((table) =>
    table.name.toLowerCase().includes(search.trim().toLowerCase()),
  );
  // What is chosen stays in sight, whatever is looked for.
  const shown = [
    ...found.filter((table) => suggested.includes(table)),
    ...found.filter((table) => !suggested.includes(table)),
  ].slice(0, FEW);

  const choose = async (name: string) => {
    setReading((current) => [...current, name]);
    setFailures((current) => without(current, name));
    try {
      const offer = await client.fetchQuery({
        queryKey: lakeKeys.offer(source.ulid, name),
        queryFn: () => lakeApi.offer(source.ulid, name),
        staleTime: 10 * 60_000,
      });
      setDrafts((current) => ({ ...current, [name]: draftOf(offer) }));
    } catch (error) {
      setFailures((current) => ({ ...current, [name]: error }));
    } finally {
      setReading((current) => current.filter((one) => one !== name));
    }
  };
  const leave = (name: string) => setDrafts((current) => without(current, name));
  const chosen = Object.entries(drafts);
  const size = chosen.reduce(
    (sum, [name, draft]) =>
      sum +
      (bytesOf(
        tables.find((table) => table.name === name)?.rowCount ?? null,
        copiedOf(draft).length,
      ) ?? 0),
    0,
  );

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted-foreground">{t('tables.hint')}</p>
      <div className="flex flex-wrap items-end gap-3">
        <div className="flex min-w-48 flex-1 flex-col gap-1.5">
          <Label htmlFor="lake-search">{t('tables.search')}</Label>
          <Input
            id="lake-search"
            type="search"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        {suggested.length > 0 && (
          <Button
            variant="outline"
            disabled={reading.length > 0}
            onClick={async () => {
              for (const table of suggested) {
                if (!drafts[table.name]) await choose(table.name);
              }
            }}
          >
            {t('tables.suggested', { count: suggested.length })}
          </Button>
        )}
      </div>
      {tables.length === 0 && <p className="text-sm text-muted-foreground">{t('tables.none')}</p>}
      {tables.length > 0 && found.length === 0 && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('tables.notFound')}
        </p>
      )}
      <ul className="flex flex-col gap-2">
        {shown.map((table) => (
          <TableChoice
            key={table.name}
            table={table}
            draft={drafts[table.name]}
            copy={mine.get(table.name)}
            suggested={suggested.includes(table)}
            reading={reading.includes(table.name)}
            failure={failures[table.name] ? problem(failures[table.name]) : undefined}
            isAdmin={isAdmin}
            choose={() => void choose(table.name)}
            leave={() => leave(table.name)}
            onChange={(draft) => setDrafts((current) => ({ ...current, [table.name]: draft }))}
          />
        ))}
      </ul>
      {found.length > shown.length && (
        <p className="text-xs text-muted-foreground">
          {t('tables.more', { count: found.length - shown.length })}
        </p>
      )}
      <p role="status" className="border-t border-border pt-3 text-sm">
        {t('tables.chosen', { count: chosen.length })}
        {chosen.length > 0 && ` · ${t('tables.size', { size: say.size(size) })}`}
      </p>
    </div>
  );
}

function TableChoice({
  table,
  draft,
  copy,
  suggested,
  reading,
  failure,
  isAdmin,
  choose,
  leave,
  onChange,
}: {
  table: SchemaTable;
  draft: Draft | undefined;
  copy: string | undefined;
  suggested: boolean;
  reading: boolean;
  failure: string | undefined;
  isAdmin: boolean;
  choose: () => void;
  leave: () => void;
  onChange: (draft: Draft) => void;
}) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const id = `table-${table.name}`;
  const personal = draft?.columns.filter((column) => column.personal !== '').length ?? 0;
  const noted = Object.keys(draft?.notes ?? {}).length;
  const none = draft !== undefined && copiedOf(draft).length === 0;

  return (
    <li className="flex flex-col gap-3 rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm">
        <Checkbox
          id={id}
          checked={draft !== undefined}
          disabled={copy !== undefined || reading}
          onCheckedChange={(checked) => (checked === true ? choose() : leave())}
        />
        <Label htmlFor={id} className="min-w-0 break-all">
          {table.name}
        </Label>
        {suggested && <Badge variant="secondary">{t('tables.suggestion')}</Badge>}
        {reading && (
          <span role="status" className="flex items-center gap-1 text-xs text-muted-foreground">
            <Loader2 aria-hidden className="h-3 w-3 animate-spin" />
            {t('tables.reading')}
          </span>
        )}
        <span className="ml-auto text-xs tabular-nums text-muted-foreground">
          {say.rows(table.rowCount)}
          {table.rowCount !== null &&
            ` · ~${say.size(bytesOf(table.rowCount, draft ? copiedOf(draft).length : table.columns.length))}`}
        </span>
      </div>
      {copy && (
        <p className="text-xs text-muted-foreground">
          <Link className="underline" to={`/lake/${copy}`}>
            {t('tables.already')}
          </Link>
        </p>
      )}
      {(table.rowCount ?? 0) >= LARGE && !copy && (
        <p className="text-xs text-amber-700 dark:text-amber-400">{t('tables.large')}</p>
      )}
      {failure && (
        <p role="alert" className="text-xs text-destructive">
          {failure}
        </p>
      )}
      {draft && (
        <details>
          <summary className="cursor-pointer rounded text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
            {t('tables.columns', { count: copiedOf(draft).length, all: draft.columns.length })}
            {personal > 0 && (
              <Badge variant="outline" className="ml-2 text-amber-700 dark:text-amber-400">
                {t('tables.personal', { count: personal })}
              </Badge>
            )}
            {noted > 0 && (
              <Badge variant="outline" className="ml-2 text-amber-700 dark:text-amber-400">
                {t('tables.look', { count: noted })}
              </Badge>
            )}
          </summary>
          <div className="mt-3">
            <ColumnChoices id={id} draft={draft} isAdmin={isAdmin} onChange={onChange} />
          </div>
        </details>
      )}
      {none && (
        <p role="alert" className="text-xs text-destructive">
          {t('tables.noColumns')}
        </p>
      )}
    </li>
  );
}

function PerTable({
  drafts,
  source,
  render,
}: {
  drafts: Drafts;
  source: DataSource;
  render: (name: string, table: SchemaTable | undefined) => React.ReactNode;
}) {
  const schema = useDatasourceSchema(source.ulid);
  return Object.entries(drafts).map(([name, draft]) => (
    <section
      key={name}
      aria-label={draft.label}
      className="flex flex-col gap-3 rounded-lg border border-border p-4"
    >
      <h3 className="break-words text-sm font-semibold">{draft.label}</h3>
      {render(
        name,
        schema.data?.schema.tables.find((table) => table.name === name),
      )}
    </section>
  ));
}

function Review({
  source,
  drafts,
  rhythm,
  pace,
  savePace,
  back,
}: {
  source: DataSource;
  drafts: Drafts;
  rhythm: Rhythm | null;
  pace: Pace;
  savePace: boolean;
  back: () => void;
}) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const say = useSay();
  const problem = useProblem();
  const navigate = useNavigate();
  const lake = useLake();
  const schema = useDatasourceSchema(source.ulid);
  const create = useCreateTable();
  const [made, setMade] = useState<string[]>([]);
  const [failures, setFailures] = useState<Record<string, unknown>>({});
  const [working, setWorking] = useState(false);
  const names = Object.keys(drafts);
  const size = names.reduce(
    (sum, name) =>
      sum +
      (bytesOf(
        schema.data?.schema.tables.find((table) => table.name === name)?.rowCount ?? null,
        copiedOf(drafts[name]).length,
      ) ?? 0),
    0,
  );
  const personal = names.flatMap((name) =>
    drafts[name].columns.filter((column) => column.personal !== ''),
  );
  const count = (treatment: string) =>
    personal.filter((column) => column.treatment === treatment).length;
  const { bytes, maxBytes } = lake.data ?? { bytes: null, maxBytes: 0 };

  // Each table is made by itself: when one is refused the others are already on their way, and
  // trying again only asks for the ones that are not there.
  const begin = async () => {
    setWorking(true);
    const wrong: Record<string, unknown> = {};
    try {
      if (savePace) await lakeApi.savePace(source.ulid, pace);
    } catch (error) {
      setFailures({ '': error });
      setWorking(false);
      return;
    }
    for (const name of names.filter((one) => !made.includes(one))) {
      try {
        await create.mutateAsync({
          ...wishOf(drafts[name], rhythm),
          dataSourceUlid: source.ulid,
          sourceTable: name,
        });
        setMade((current) => [...current, name]);
      } catch (error) {
        wrong[name] = error;
      }
    }
    setFailures(wrong);
    setWorking(false);
    if (Object.keys(wrong).length === 0) void navigate('/lake');
  };

  const lines: [string, string][] = [
    [
      t('review.copy'),
      t('review.copies', { count: names.length, source: source.name, when: say.rhythm(rhythm) }),
    ],
    [
      t('review.space'),
      bytes === null
        ? t('review.size', { size: say.size(size) })
        : t('review.sizeOf', {
            size: say.size(size),
            free: say.size(Math.max(0, maxBytes - bytes)),
          }),
    ],
    [
      t('review.weight'),
      [
        t('review.oneAtATime'),
        pace.rowsPerSecond > 0 && t('pace.perSecond', { rows: say.count(pace.rowsPerSecond) }),
        pace.hours &&
          t('review.hours', {
            from: `${String(pace.hours.from).padStart(2, '0')}:00`,
            to: `${String(pace.hours.to).padStart(2, '0')}:00`,
          }),
      ]
        .filter(Boolean)
        .join(' · '),
    ],
    [
      t('review.personal'),
      personal.length === 0
        ? t('review.noPersonal')
        : (['leave_out', 'mask', 'code', ''] as const)
            .filter((treatment) => count(treatment) > 0)
            .map((treatment) =>
              t(`review.treated.${treatment || 'keep'}`, { count: count(treatment) }),
            )
            .join(' · '),
    ],
  ];

  return (
    <div className="flex flex-col gap-4">
      <dl className="flex flex-col divide-y divide-border rounded-lg border border-border">
        {lines.map(([name, value]) => (
          <div key={name} className="grid gap-1 p-3 text-sm sm:grid-cols-[12rem_1fr]">
            <dt className="text-muted-foreground">{name}</dt>
            <dd className="break-words">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="text-sm text-muted-foreground">{t('review.nothingWritten')}</p>
      <h3 className="text-sm font-semibold">{t('new.names.tables')}</h3>
      <ul className="flex flex-col gap-1.5 text-sm">
        {names.map((name) => (
          <li key={name} className="flex flex-col">
            <span className="flex items-center gap-1.5">
              {made.includes(name) && (
                <Check aria-hidden className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
              )}
              {drafts[name].label}
              {made.includes(name) && <span className="sr-only">{t('review.made')}</span>}
            </span>
            {failures[name] !== undefined && (
              <span role="alert" className="text-xs text-destructive">
                {problem(failures[name])}
              </span>
            )}
          </li>
        ))}
      </ul>
      {failures[''] !== undefined && <ErrorBox error={failures['']} />}
      <div className="flex flex-wrap justify-between gap-2">
        <Button variant="outline" disabled={working || made.length > 0} onClick={back}>
          {tCommon('back')}
        </Button>
        <div className="flex flex-wrap gap-2">
          {made.length > 0 && !working && (
            <Button asChild variant="outline">
              <Link to="/lake">{t('review.seeLake')}</Link>
            </Button>
          )}
          <Button disabled={working} onClick={() => void begin()}>
            {working && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
            {t(made.length > 0 ? 'review.again' : 'review.begin')}
          </Button>
        </div>
      </div>
    </div>
  );
}
