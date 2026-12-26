/** /goals/:ulid — the numbers of one goal, year by year, month by month or day by day. */
import { ArrowLeft, ChevronLeft, ChevronRight, FileUp, Pencil, Trash2 } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useBlocker, useNavigate, useParams } from 'react-router';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Tabs, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import {
  GOAL_UNITS,
  type GoalChange,
  type GoalUnit,
  type GoalValue,
  type OpenGoal,
  type ReadGoals,
  useDeleteGoal,
  useGoal,
  useReadGoals,
  useSaveValues,
} from './api';
import { GoalNow, whoseOf } from './GoalNow';
import { GoalForm } from './GoalForm';
import { PartChoice } from './PartChoice';
import { pageOf, periodsOf, thisPage, titleOf, turn } from './periods';

export function GoalPage() {
  const { t } = useTranslation('goals');
  const { ulid = '' } = useParams();
  const query = useGoal(ulid);

  if (query.isPending) return <Skeleton className="mx-auto h-80 w-full max-w-4xl" />;
  if (query.isError) {
    return (
      <div role="alert" className="mx-auto flex max-w-4xl flex-col items-start gap-3 text-sm">
        <p className="text-destructive">{errorText(query.error)}</p>
        <Button variant="outline" asChild>
          <Link to="/goals">{t('back')}</Link>
        </Button>
      </div>
    );
  }
  return <Values key={ulid} goal={query.data} />;
}

const keyOf = (part: string, unit: GoalUnit, startsOn: string) =>
  JSON.stringify([part, unit, startsOn]);

function Values({ goal }: { goal: OpenGoal }) {
  const { t, i18n } = useTranslation('goals');
  const navigate = useNavigate();
  const save = useSaveValues(goal.ulid);
  const remove = useDeleteGoal();
  const read = useReadGoals();
  const file = useRef<HTMLInputElement>(null);

  const [unit, setUnit] = useState(() => usualUnit(goal));
  const [page, setPage] = useState(thisPage);
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [isEditing, setIsEditing] = useState(false);
  const [found, setFound] = useState<ReadGoals | null>(null);

  /** Whose the values of the grid are. Empty is of everything. */
  const [part, setPart] = useState(() => goal.values.find((one) => one.part)?.part ?? '');
  const [added, setAdded] = useState<string[]>([]);

  const saved = new Map(
    goal.values.map((one) => [keyOf(one.part ?? '', one.unit, one.startsOn), one.value]),
  );
  const changes: GoalChange[] = Object.entries(edits).flatMap(([key, text]) => {
    const value = text.trim() === '' ? null : Number(text);
    if (value === (saved.get(key) ?? null)) return [];
    const [whose, of, startsOn] = JSON.parse(key) as [string, GoalUnit, string];
    return [{ ...(whose && { part: whose }), unit: of, startsOn, value }];
  });
  const isWrong = changes.some(({ value }) => value !== null && !(value >= 0));
  const isDirty = changes.length > 0;

  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      isDirty && currentLocation.pathname !== nextLocation.pathname,
  );
  useEffect(() => {
    if (!isDirty) return;
    const ask = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener('beforeunload', ask);
    return () => window.removeEventListener('beforeunload', ask);
  }, [isDirty]);

  const periods = periodsOf(unit, page, i18n.language);
  const textOf = (startsOn: string) => {
    const key = keyOf(part, unit, startsOn);
    return edits[key] ?? String(saved.get(key) ?? '');
  };
  const write = (values: [startsOn: string, text: string, whose?: string][]) =>
    setEdits((now) => ({
      ...now,
      ...Object.fromEntries(
        values.map(([startsOn, text, whose = part]) => [keyOf(whose, unit, startsOn), text]),
      ),
    }));
  const first = periods.map(({ startsOn }) => textOf(startsOn)).find((text) => text !== '');
  const isEmpty = ({ startsOn }: { startsOn: string }) => textOf(startsOn) === '';

  const open = (chosen: File) => {
    setFound(null);
    read.mutate(
      { file: chosen, unit, locale: i18n.language, parts: goal.by !== null },
      {
        onSuccess: (read) => {
          const sheet = goal.customers ? byName(read, goal.customers) : read;
          setFound(sheet);
          write(
            sheet.values.map(({ startsOn, value, part = '' }) => [startsOn, String(value), part]),
          );
          const [first] = sheet.values;
          if (!first) return;
          setPage(pageOf(first.startsOn));
          setPart(first.part ?? '');
          setAdded((now) => [...now, ...sheet.values.flatMap((one) => one.part ?? [])]);
        },
      },
    );
  };

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-1 basis-64 items-start gap-2">
          <Button variant="ghost" size="icon" asChild aria-label={t('back')}>
            <Link to="/goals">
              <ArrowLeft aria-hidden className="h-4 w-4" />
            </Link>
          </Button>
          <div className="min-w-0">
            <h1 className="break-words text-xl font-semibold">{goal.name}</h1>
            <p className="mt-1 break-words text-sm text-muted-foreground">
              {goal.dataset.name} · {goal.metricLabel} · {t(`kinds.${goal.kind}`)}
              {goal.by && ` · ${whoseOf(goal, t)}`}
            </p>
          </div>
        </div>
        {goal.canEdit && (
          <div className="flex shrink-0 gap-1">
            <Button variant="outline" size="sm" onClick={() => setIsEditing(true)}>
              <Pencil aria-hidden className="h-4 w-4" />
              {t('edit')}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              aria-label={t('remove', { name: goal.name })}
              title={t('remove', { name: goal.name })}
              disabled={remove.isPending || isDirty}
              onClick={() =>
                remove.mutate(goal.ulid, {
                  onSuccess: () => {
                    toast.success(t('removed', { name: goal.name }));
                    void navigate('/goals');
                  },
                  onError: (error) => toast.error(errorText(error)),
                })
              }
            >
              <Trash2 aria-hidden className="h-4 w-4" />
            </Button>
          </div>
        )}
      </header>

      <GoalNow goal={goal} isOpen />

      {goal.by !== null && (
        <PartChoice
          goal={goal}
          added={added}
          value={part}
          onChange={setPart}
          onAdd={(name) => {
            setAdded((now) => [...now, name]);
            setPart(name);
          }}
        />
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <Tabs value={unit} onValueChange={(value) => setUnit(value as GoalUnit)}>
          <TabsList aria-label={t('unit')}>
            {GOAL_UNITS.map((one) => (
              <TabsTrigger key={one} value={one}>
                {t(`units.${one}`)}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <div className="flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('before')}
            onClick={() => setPage(turn(unit, page, -1))}
          >
            <ChevronLeft aria-hidden className="h-4 w-4" />
          </Button>
          <span aria-live="polite" className="min-w-32 text-center text-sm font-medium">
            {titleOf(unit, page, i18n.language)}
          </span>
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('after')}
            onClick={() => setPage(turn(unit, page, 1))}
          >
            <ChevronRight aria-hidden className="h-4 w-4" />
          </Button>
        </div>
      </div>

      <p className="text-sm text-muted-foreground">{t(`unitHints.${unit}`)}</p>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
        {periods.map(({ startsOn, label }) => (
          <label key={startsOn} className="flex min-w-0 flex-col gap-1 text-sm">
            <span className="text-muted-foreground first-letter:uppercase">{label}</span>
            <Input
              type="number"
              min={0}
              step="any"
              inputMode="decimal"
              readOnly={!goal.canEdit}
              placeholder="—"
              value={textOf(startsOn)}
              onChange={(event) => write([[startsOn, event.target.value]])}
            />
          </label>
        ))}
      </div>

      {goal.canEdit && (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            disabled={!isDirty || isWrong || save.isPending}
            onClick={() =>
              save.mutate(changes, {
                onSuccess: () => {
                  setEdits({});
                  setFound(null);
                  toast.success(t('saved'));
                },
              })
            }
          >
            {isDirty ? t('saveMany', { count: changes.length }) : t('common:save')}
          </Button>
          {isDirty && (
            <Button
              variant="outline"
              disabled={save.isPending}
              onClick={() => {
                setEdits({});
                setFound(null);
              }}
            >
              {t('discard')}
            </Button>
          )}
          {first !== undefined && periods.some(isEmpty) && (
            <Button
              variant="outline"
              onClick={() =>
                write(periods.filter(isEmpty).map(({ startsOn }) => [startsOn, first]))
              }
            >
              {t('fill', { value: first })}
            </Button>
          )}
          <Button variant="outline" disabled={read.isPending} onClick={() => file.current?.click()}>
            <FileUp aria-hidden className="h-4 w-4" />
            {t(read.isPending ? 'reading' : 'import')}
          </Button>
          <input
            ref={file}
            type="file"
            hidden
            accept=".csv,.txt,.xlsx,.xls,.ods"
            aria-label={t('import')}
            onChange={(event) => {
              const chosen = event.target.files?.[0];
              // The same file may be chosen again after it is changed.
              event.target.value = '';
              if (chosen) open(chosen);
            }}
          />
          <p className="basis-full text-xs text-muted-foreground">
            {t('importHint', { unit: t(`units.${unit}`).toLocaleLowerCase(i18n.language) })}
            {goal.by !== null && ` ${t('importParts')}`}
          </p>
        </div>
      )}
      {(save.isError || read.isError) && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(save.error ?? read.error)}
        </p>
      )}
      {found && (
        <section role="status" className="rounded-lg border border-border p-4 text-sm">
          <p>
            {found.values.length > 0
              ? t('found', { count: found.values.length })
              : t('foundNothing')}
          </p>
          {found.skipped.length > 0 && (
            <>
              <p className="mt-2 font-medium">{t('skipped', { count: found.skipped.length })}</p>
              <ul className="mt-1 max-h-40 list-disc overflow-y-auto pl-5 text-muted-foreground">
                {found.skipped.map(({ text, reason }, i) => (
                  <li key={i} className="break-words">
                    {text}: {t(`reasons.${reason}`)}
                  </li>
                ))}
              </ul>
            </>
          )}
        </section>
      )}

      <Dialog open={isEditing} onOpenChange={setIsEditing}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('editTitle')}</DialogTitle>
            <DialogDescription>{t('formHint')}</DialogDescription>
          </DialogHeader>
          <GoalForm
            goal={goal}
            onCancel={() => setIsEditing(false)}
            onDone={() => setIsEditing(false)}
          />
        </DialogContent>
      </Dialog>
      <AlertDialog open={blocker.state === 'blocked'}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('leave.title')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('leave.text', { count: changes.length })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={() => blocker.reset?.()}>
              {t('leave.stay')}
            </AlertDialogCancel>
            <AlertDialogAction onClick={() => blocker.proceed?.()}>
              {t('leave.go')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

/** Months, unless something else was written. */
const usualUnit = ({ values }: OpenGoal): GoalUnit =>
  (['month', 'day', 'year'] as const).find((unit) => values.some((one) => one.unit === unit)) ??
  'month';

/** A spreadsheet has the names of the customers. One that nobody knows is left out. */
function byName(read: ReadGoals, customers: { ulid: string; name: string }[]): ReadGoals {
  const known = new Map(customers.map(({ ulid, name }) => [name.toLocaleLowerCase(), ulid]));
  const values: GoalValue[] = [];
  const skipped = [...read.skipped];
  for (const { part, ...one } of read.values) {
    const ulid = part && known.get(part.toLocaleLowerCase());
    if (!part) values.push(one);
    else if (ulid) values.push({ ...one, part: ulid });
    else skipped.push({ text: `${part} · ${one.startsOn}`, reason: 'part' });
  }
  return { values, skipped };
}
