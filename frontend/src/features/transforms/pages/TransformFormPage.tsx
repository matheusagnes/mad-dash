/**
 * /transforms/new and /transforms/:ulid/edit: the query, and how the table is made of it. A question
 * of the explorer comes with the navigation, and stays as a question over its model.
 */
import { ArrowLeft, Play } from 'lucide-react';
import { useState } from 'react';
import { flushSync } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate, useParams } from 'react-router';
import { SqlModelEditor } from '@/features/datasets/components/SqlModelEditor';
import { useDatasourceSchema } from '@/features/datasources/queries';
import { useSay } from '@/features/lake/lib/say';
import { useLake } from '@/features/lake/queries';
import { ResultsGrid } from '@/features/widgets/components/sql/ResultsGrid';
import { useRunPart } from '@/features/widgets/queries';
import { cn } from '@/lib/cn';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { CodeFields, FIRST_CODE } from '../components/CodeFields';
import { ChecksFields, isWhole } from '../components/ChecksFields';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { HowFields, type How, type Known } from '../components/HowFields';
import { TagsField } from '../components/TagsField';
import { FlowEditor } from '../flow/FlowEditor';
import { QuestionFlow } from '../flow/QuestionFlow';
import { isDrawn, useDrawing } from '../flow/use-drawing';
import { tableNameOf } from '../lib/state';
import {
  useCreateTransform,
  useLimits,
  useTransform,
  useTransforms,
  useUpdateTransform,
} from '../queries';
import type { AskedQuestion, Transform, Wish } from '../types';

export function NewTransformPage() {
  const lake = useLake();
  const { t } = useTranslation('transforms');
  const question = useLocation().state as AskedQuestion | null;
  const source = lake.data?.dataSourceUlid;

  return (
    <Page title={t('add')} back="/transforms">
      {lake.isPending && <Skeleton className="h-72" />}
      {lake.isError && <ErrorBox error={lake.error} retry={lake.refetch} />}
      {lake.isSuccess && !source && <p className="text-sm">{t('empty.noLakeHint')}</p>}
      {source && <Form source={source} made={null} question={question} />}
    </Page>
  );
}

export function EditTransformPage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  // The question of this table, back from the explorer.
  const question = useLocation().state as AskedQuestion | null;
  const made = useTransform(ulid);
  return (
    <Page title={made.data?.label ?? ''} back={`/transforms/${ulid}`}>
      {made.isPending && <Skeleton className="h-72" />}
      {made.isError && <ErrorBox error={made.error} retry={made.refetch} />}
      {made.isSuccess && (
        <Form
          key={made.data.ulid}
          source={made.data.dataSourceUlid}
          made={made.data}
          question={question}
        />
      )}
    </Page>
  );
}

function Page({
  title,
  back,
  children,
}: {
  title: string;
  back: string;
  children: React.ReactNode;
}) {
  const { t } = useTranslation('common');
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header className="flex items-center gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={t('back')}>
          <Link to={back}>
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <h1 className="min-w-0 break-words text-xl font-semibold text-foreground">{title}</h1>
      </header>
      {children}
    </div>
  );
}

/** The columns that are known without running the query: the ones that were chosen before. */
function chosenIn(made: Transform | null): Known[] {
  if (!made?.changedColumn) return [];
  return [
    { name: made.changedColumn, type: 'datetime' },
    ...made.key.filter((name) => name !== made.changedColumn).map((name) => ({ name, type: '' })),
  ];
}

function Views({
  view,
  onChange,
}: {
  view: 'drawing' | 'sql';
  onChange: (view: 'drawing' | 'sql') => void;
}) {
  const { t } = useTranslation('transforms');
  return (
    <div
      role="group"
      aria-label={t('flow.views')}
      className="flex self-start rounded-md border border-border p-0.5"
    >
      {(['drawing', 'sql'] as const).map((one) => (
        <button
          key={one}
          type="button"
          aria-pressed={view === one}
          onClick={() => onChange(one)}
          className={cn(
            'rounded px-3 py-1.5 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            view === one
              ? 'bg-accent text-accent-foreground'
              : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {t(`flow.view.${one}`)}
        </button>
      ))}
    </div>
  );
}

/** What a code may take, in backend/transforms/python.go. */
const CODE_MINUTES = 5;

const exampleOf = (reads: string[]) =>
  FIRST_CODE.replace('(TABLE)', `(${reads.join(', ') || 'TABLE'})`).replaceAll(
    'TABLE',
    reads[0] ?? 'TABLE',
  );

function Form({
  source,
  made,
  question,
}: {
  source: string;
  made: Transform | null;
  question: AskedQuestion | null;
}) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const navigate = useNavigate();
  const problem = useProblem();
  const say = useSay();
  const limits = useLimits();
  const schema = useDatasourceSchema(source);
  const run = useRunPart(source);
  const create = useCreateTransform();
  const update = useUpdateTransform(made?.ulid ?? '');
  const saving = made ? update : create;
  const [label, setLabel] = useState(made?.label ?? '');
  const [name, setName] = useState<string | null>(null);
  const [description, setDescription] = useState(made?.description ?? '');
  const [sql, setSql] = useState(made?.sql ?? '');
  const [language, setLanguage] = useState<'sql' | 'python'>(made?.code ? 'python' : 'sql');
  const [code, setCode] = useState(made?.code ?? FIRST_CODE);
  const [reads, setReads] = useState<string[]>(made?.code ? made.reads : []);
  const [tried, setTried] = useState<Known[]>([]);
  const [tags, setTags] = useState(made?.tags ?? []);
  const [checks, setChecks] = useState(made?.checks ?? []);
  const others = useTransforms();
  const [how, setHow] = useState<How>({
    mode: made?.mode ?? 'whole',
    changedColumn: made?.changedColumn ?? '',
    overlap: made?.overlap ?? 24,
    key: made?.key ?? [],
  });
  const asked: AskedQuestion | null =
    question ??
    (made?.datasetUlid ? { datasetUlid: made.datasetUlid, spec: made.question ?? {} } : null);
  const ofModel = asked?.datasetUlid ?? null;
  const [view, setView] = useState<'drawing' | 'sql'>(isDrawn(sql) ? 'drawing' : 'sql');
  const drawing = useDrawing(
    sql,
    setSql,
    ofModel === null && language === 'sql' && view === 'drawing',
  );
  const columns: Known[] = run.data?.columns ?? chosenIn(made);
  const table = made?.name ?? name ?? tableNameOf(label);
  const python = ofModel === null && language === 'python';
  const mayPython = limits.data?.python.installed === true && limits.data.python.enabled;
  const known = (schema.data?.schema?.tables ?? []).map((one) => one.name);
  const ready =
    label.trim() !== '' &&
    table !== '' &&
    (ofModel !== null ||
      (python ? code.trim() !== '' && reads.length > 0 : sql.trim() !== '' && !drawing.isBehind)) &&
    checks.every(isWhole) &&
    (python || how.mode === 'whole' || (how.changedColumn !== '' && how.key.length > 0));

  const save = () => {
    const changed = how.mode === 'changed' && !python;
    const wish: Wish = {
      label: label.trim(),
      description: description.trim() || null,
      mode: changed ? 'changed' : 'whole',
      changedColumn: changed ? how.changedColumn : null,
      overlap: changed ? how.overlap : 0,
      key: changed ? how.key : [],
      tags,
      checks,
      ...(ofModel !== null
        ? { datasetUlid: ofModel, question: asked?.spec }
        : python
          ? { code, reads }
          : { sql }),
    };
    const onSuccess = (saved: Transform | null) => {
      toast.success(t('saved'));
      void navigate(`/transforms/${saved?.ulid ?? ''}`);
    };
    if (made) update.mutate(wish, { onSuccess });
    else create.mutate({ ...wish, dataSourceUlid: source, name: table }, { onSuccess });
  };

  // Not a form: the buttons of the editor would save it.
  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-1.5">
          <Label htmlFor="transform-label">{t('label')}</Label>
          <Input
            id="transform-label"
            maxLength={120}
            required
            value={label}
            onChange={(event) => setLabel(event.target.value)}
          />
        </div>
        <div className="flex min-w-0 flex-col gap-1.5">
          <Label htmlFor="transform-name">{t('name')}</Label>
          <Input
            id="transform-name"
            maxLength={63}
            required
            readOnly={made !== null}
            value={table}
            aria-describedby="transform-name-hint"
            onChange={(event) => setName(event.target.value)}
          />
          <p id="transform-name-hint" className="text-xs text-muted-foreground">
            {t(made ? 'nameStays' : 'nameHint')}
          </p>
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="transform-description">{t('description')}</Label>
        <textarea
          id="transform-description"
          rows={2}
          maxLength={2000}
          value={description}
          className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          onChange={(event) => setDescription(event.target.value)}
        />
      </div>

      <section className="flex min-w-0 flex-col gap-3">
        <h2 className="text-sm font-semibold">{t('query')}</h2>
        {ofModel === null && (mayPython || python) && (
          <div role="radiogroup" aria-label={t('python.with')} className="flex flex-wrap gap-4">
            {(['sql', 'python'] as const).map((one) => (
              <label key={one} className="flex cursor-pointer items-center gap-2 text-sm">
                <input
                  type="radio"
                  name="transform-language"
                  className="accent-primary"
                  checked={language === one}
                  onChange={() => setLanguage(one)}
                />
                {one === 'sql' ? 'SQL' : 'Python'}
              </label>
            ))}
          </div>
        )}
        {python ? (
          <CodeFields
            source={source}
            tables={known.filter((one) => one !== made?.name)}
            reads={reads}
            code={code}
            onReads={(next) => {
              setReads(next);
              // Until somebody writes something else, the example has the names of the tables.
              if (code === exampleOf(reads)) setCode(exampleOf(next));
            }}
            onCode={setCode}
            onColumns={setTried}
          />
        ) : asked !== null ? (
          <QuestionFlow asked={asked} made={made?.ulid ?? null} />
        ) : (
          <>
            <Views view={view} onChange={setView} />
            <p className="text-sm text-muted-foreground">
              {t(view === 'sql' ? 'queryHint' : 'flow.hint')}
            </p>
            {view === 'drawing' ? (
              <>
                <FlowEditor
                  source={source}
                  drawing={drawing}
                  tables={schema.data?.schema.tables ?? []}
                />
                <Button
                  variant="outline"
                  className="self-start"
                  disabled={sql.trim() === '' || drawing.isBehind || run.isPending}
                  onClick={() => run.mutate({ sql })}
                >
                  <Play aria-hidden className="mr-1 h-4 w-4" />
                  {t('flow.run')}
                </Button>
                {run.isError && (
                  <p role="alert" className="text-sm font-medium text-destructive">
                    {errorText(run.error)}
                  </p>
                )}
              </>
            ) : (
              <>
                {drawing.isBehind && (
                  <p role="status" className="text-sm">
                    {t('flow.behind')}
                  </p>
                )}
                <SqlModelEditor
                  value={sql}
                  // Later, the editor would get back the text from before the last letters.
                  onChange={(text) =>
                    flushSync(() => {
                      if (text !== sql) drawing.forget();
                      setSql(text);
                    })
                  }
                  onRun={() => run.mutate({ sql })}
                  running={run.isPending}
                  canRun={sql.trim() !== '' && !run.isPending}
                  error={run.error}
                  schema={schema.data?.schema ?? null}
                  dataSourceUlid={source}
                  onValues={() => {}}
                />
              </>
            )}
            {run.data && <ResultsGrid result={run.data} />}
          </>
        )}
      </section>

      <TagsField
        id="transform-tags"
        label={t('tags.label')}
        hint={t('tags.hint')}
        value={tags}
        known={(others.data ?? []).flatMap((one) => one.tags)}
        onChange={setTags}
      />
      {ofModel === null && !python && <HowFields how={how} columns={columns} onChange={setHow} />}
      <ChecksFields
        checks={checks}
        columns={(python ? tried : columns).map((column) => column.name)}
        onChange={setChecks}
      />
      <p className="text-sm text-muted-foreground">
        {t('whoSees')}{' '}
        {limits.data &&
          t('limits', {
            rows: say.count(limits.data.rows),
            minutes: python ? CODE_MINUTES : Math.max(1, Math.round(limits.data.seconds / 60)),
          })}
      </p>
      {saving.isError && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {problem(saving.error)}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <Button asChild variant="outline">
          <Link to={made ? `/transforms/${made.ulid}` : '/transforms'}>{tCommon('cancel')}</Link>
        </Button>
        <Button disabled={!ready || saving.isPending} onClick={save}>
          {t(made ? 'save' : 'create')}
        </Button>
      </div>
    </div>
  );
}
