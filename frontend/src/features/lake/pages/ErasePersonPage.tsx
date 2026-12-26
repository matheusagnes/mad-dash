/**
 * /lake/people: somebody asked to be forgotten. Finds where they are by what identifies them, and
 * takes them out of every version of the tables. Who was erased is never shown again.
 */
import { useMutation } from '@tanstack/react-query';
import { ArrowLeft, Search } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/shared/ui/alert-dialog';
import { useCurrentRole } from '@/features/organizations/queries';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { lakeApi } from '../api';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { useSay } from '../lib/say';
import { useErase, useEraseAgain, useErasures } from '../queries';
import type { Erasure, Place, Trace } from '../types';

const MOST = 5;
const keyOf = (place: Place) => `${place.tableUlid} ${place.column}`;

export function ErasePersonPage() {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const { isAdmin, isPending } = useCurrentRole();

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <header className="flex items-start gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to="/lake">
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <div>
          <h1 className="text-xl font-semibold text-foreground">{t('person.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('person.subtitle')}</p>
        </div>
      </header>
      {isPending ? (
        <Skeleton className="h-40" />
      ) : isAdmin ? (
        <>
          <Find />
          <Erased />
        </>
      ) : (
        <p className="text-sm">{t('person.onlyAdmins')}</p>
      )}
    </div>
  );
}

function Find() {
  const { t } = useTranslation('lake');
  const [text, setText] = useState('');
  const find = useMutation({ mutationFn: lakeApi.find });
  const values = [...new Set(text.split('\n').map((line) => line.trim()))].filter(Boolean);
  const tooMany = values.length > MOST;
  const look = (event: FormEvent) => {
    event.preventDefault();
    if (values.length > 0 && !tooMany) find.mutate(values);
  };

  return (
    <>
      <form onSubmit={look} className="flex flex-col gap-2">
        <label htmlFor="person" className="text-sm font-medium">
          {t('person.who')}
        </label>
        <p id="person-help" className="text-xs text-muted-foreground">
          {t('person.whoHelp')}
        </p>
        <textarea
          id="person"
          rows={3}
          value={text}
          autoComplete="off"
          spellCheck={false}
          aria-describedby="person-help"
          aria-invalid={tooMany}
          onChange={(event) => {
            setText(event.target.value);
            find.reset();
          }}
          className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        />
        {tooMany && (
          <p role="alert" className="text-xs text-destructive">
            {t('person.tooMany', { count: MOST })}
          </p>
        )}
        <Button
          type="submit"
          className="w-fit"
          disabled={values.length === 0 || tooMany || find.isPending}
        >
          <Search aria-hidden className="h-4 w-4" />
          {t(find.isPending ? 'person.looking' : 'person.look')}
        </Button>
      </form>
      {find.isError && <ErrorBox error={find.error} />}
      {find.isSuccess && (
        <Found
          key={find.submittedAt}
          trace={find.data}
          values={find.variables}
          done={() => {
            setText('');
            find.reset();
          }}
        />
      )}
    </>
  );
}

function Found({ trace, values, done }: { trace: Trace; values: string[]; done: () => void }) {
  const { t } = useTranslation('lake');
  const { t: tCommon } = useTranslation('common');
  const say = useSay();
  const problem = useProblem();
  const erase = useErase();
  const [chosen, setChosen] = useState(
    () => new Set(trace.places.filter((place) => place.sure).map(keyOf)),
  );
  const places = trace.places.filter((place) => chosen.has(keyOf(place)));
  const choose = (place: Place, on: boolean) =>
    setChosen((before) => {
      const next = new Set(before);
      if (on) next.add(keyOf(place));
      else next.delete(keyOf(place));
      return next;
    });

  return (
    <section className="flex flex-col gap-4 rounded-lg border border-border p-4" aria-live="polite">
      {trace.places.length === 0 ? (
        <p className="text-sm">{t('person.nowhere')}</p>
      ) : (
        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-sm font-semibold">{t('person.found')}</legend>
          <p className="text-xs text-muted-foreground">{t('person.foundHelp')}</p>
          {trace.places.map((place) => (
            <label key={keyOf(place)} className="flex items-start gap-3 text-sm">
              <Checkbox
                className="mt-0.5"
                checked={chosen.has(keyOf(place))}
                onCheckedChange={(on) => choose(place, on === true)}
              />
              <span className="min-w-0 break-words">
                {place.table} · {place.column}
                <span className="block text-xs text-muted-foreground">
                  {say.rows(place.rows)}
                  {!place.sure && ` · ${t('person.unsure')}`}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
      )}
      {trace.mentions.length > 0 && (
        <div className="text-sm">
          <p>{t('person.mentions')}</p>
          <ul className="mt-1 list-disc pl-5 text-muted-foreground">
            {trace.mentions.map((one) => (
              <li key={`${one.table} ${one.column}`} className="break-words">
                {one.table} · {one.column} ({say.rows(one.rows)})
              </li>
            ))}
          </ul>
        </div>
      )}
      {trace.places.length > 0 && (
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button
              variant="destructive"
              className="w-fit"
              disabled={places.length === 0 || erase.isPending}
            >
              {t('person.erase')}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t('person.sureTitle')}</AlertDialogTitle>
              <AlertDialogDescription asChild>
                <ul className="list-disc space-y-1 pl-5 text-left">
                  <li>
                    {t('person.sureRows', {
                      rows: say.rows(places.reduce((sum, place) => sum + place.rows, 0)),
                      columns: places.map((one) => `${one.table} · ${one.column}`).join(', '),
                    })}
                  </li>
                  <li>{t('person.sureVersions')}</li>
                  <li>{t('person.sureOrigin')}</li>
                  <li>{t('person.sureBackup')}</li>
                </ul>
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
              <AlertDialogAction
                className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                onClick={() =>
                  erase.mutate(
                    { values, places },
                    {
                      onSuccess: () => {
                        toast.success(t('person.began'));
                        done();
                      },
                      onError: (error) => toast.error(problem(error)),
                    },
                  )
                }
              >
                {t('person.erase')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
    </section>
  );
}

const looks: Record<Erasure['status'], 'secondary' | 'outline' | 'destructive'> = {
  erasing: 'secondary',
  done: 'outline',
  failed: 'destructive',
};

function Erased() {
  const { t } = useTranslation('lake');
  const say = useSay();
  const problem = useProblem();
  const { t: tError } = useTranslation('errors');
  const erasures = useErasures();
  const again = useEraseAgain();

  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-sm font-semibold">{t('person.before')}</h2>
      <p className="text-xs text-muted-foreground">{t('person.beforeHelp')}</p>
      {erasures.isPending && <Skeleton className="h-20" />}
      {erasures.isError && <ErrorBox error={erasures.error} retry={erasures.refetch} />}
      {erasures.data?.length === 0 && <p className="text-sm">{t('person.none')}</p>}
      <ul className="flex flex-col gap-3">
        {erasures.data?.map((one) => (
          <li key={one.ulid} className="flex flex-col gap-2 rounded-lg border border-border p-4">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span>{say.moment(one.createdAt)}</span>
              <Badge variant={looks[one.status]}>{t(`person.status.${one.status}`)}</Badge>
              {one.by && <span className="text-muted-foreground">{one.by}</span>}
              {one.status === 'failed' && (
                <Button
                  size="sm"
                  variant="outline"
                  className="ml-auto"
                  disabled={again.isPending}
                  onClick={() =>
                    again.mutate(one.ulid, { onError: (error) => toast.error(problem(error)) })
                  }
                >
                  {t('person.again')}
                </Button>
              )}
            </div>
            {one.error && (
              <p className="text-sm text-destructive">
                {tError(one.error, { defaultValue: tError('http.unexpected') })}
              </p>
            )}
            <p className="break-words text-xs text-muted-foreground">
              {one.columns
                .map((place) => `${place.table} · ${place.column}: ${say.rows(place.rows)}`)
                .join(' — ')}
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}
