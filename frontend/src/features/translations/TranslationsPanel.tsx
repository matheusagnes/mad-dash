/** Settings › Translations, for administrators: what a dashboard says in the page of a customer. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import {
  useDashboard,
  useDashboardList,
  useDashboardVersion,
  usePublishedCards,
} from '@/features/dashboards/queries';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  isLocale,
  type Translation,
  useLanguages,
  useSaveTranslations,
  useTranslations,
} from './api';
import { joined, LONGEST, pasted, textsOf } from './texts';

const COMMON = ['pt-BR', 'en', 'es', 'fr', 'de', 'it'];

function nameOf(locale: string, language: string): string {
  try {
    return new Intl.DisplayNames(language, { type: 'language' }).of(locale) ?? locale;
  } catch {
    return locale;
  }
}

export function TranslationsPanel() {
  const { t, i18n } = useTranslation('translations');
  const id = useId();
  const languages = useLanguages();
  const [typed, type] = useState('');
  const [locale, setLocale] = useState('');
  const known = (languages.data ?? []).map((one) => one.locale);
  const open = (next: string) => {
    if (isLocale(next)) setLocale(next);
  };

  return (
    <section aria-labelledby={`${id}-title`} className="flex flex-col gap-4">
      <header>
        <h2 id={`${id}-title`} className="text-base font-semibold">
          {t('title')}
        </h2>
        <p className="max-w-3xl text-sm text-muted-foreground">{t('hint')}</p>
      </header>

      {languages.isPending && <Skeleton className="h-16 w-full" />}
      {languages.isError && (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm"
        >
          {t('failed')}
          <Button size="sm" variant="outline" onClick={() => void languages.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {languages.isSuccess && (
        <>
          {known.length > 0 && (
            <ul className="flex flex-wrap gap-2">
              {languages.data.map((one) => (
                <li key={one.locale}>
                  <Button
                    size="sm"
                    variant={one.locale === locale ? 'default' : 'outline'}
                    aria-pressed={one.locale === locale}
                    onClick={() => open(one.locale)}
                  >
                    {nameOf(one.locale, i18n.language)} · {one.texts}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(event) => {
              event.preventDefault();
              open(typed.trim());
            }}
          >
            <div className="flex w-44 flex-col gap-1">
              <Label htmlFor={`${id}-locale`}>{t('language')}</Label>
              <Input
                id={`${id}-locale`}
                list={`${id}-common`}
                placeholder="es"
                maxLength={20}
                value={typed}
                onChange={(event) => type(event.target.value)}
              />
              <datalist id={`${id}-common`}>
                {COMMON.filter((one) => !known.includes(one)).map((one) => (
                  <option key={one} value={one}>
                    {nameOf(one, i18n.language)}
                  </option>
                ))}
              </datalist>
            </div>
            <Button type="submit" variant="outline" disabled={!isLocale(typed.trim())}>
              {t('open')}
            </Button>
          </form>
          {locale !== '' && <Language key={locale} locale={locale} />}
        </>
      )}
    </section>
  );
}

function Language({ locale }: { locale: string }) {
  const { t, i18n } = useTranslation('translations');
  const query = useTranslations(locale);
  if (query.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm">
        {t('failed')}
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  if (!query.data) return <Skeleton className="h-40 w-full" />;
  return <Texts locale={locale} name={nameOf(locale, i18n.language)} stored={query.data} />;
}

function Texts({ locale, name, stored }: { locale: string; name: string; stored: Translation[] }) {
  const { t } = useTranslation(['translations', 'common']);
  const id = useId();
  const save = useSaveTranslations(locale);
  const [rows, setRows] = useState(stored);
  const [source, setSource] = useState('');
  const [sheet, setSheet] = useState('');
  const [board, setBoard] = useState('');
  const boards = useDashboardList('');
  const missing = rows.filter(({ text }) => text.trim() === '').length;

  const add = (more: Translation[]) => setRows((now) => joined(now, more));
  const store = () =>
    save.mutate(
      rows
        .map((row) => ({ source: row.source, text: row.text.trim() }))
        .filter(({ text }) => text !== ''),
      {
        onSuccess: () => toast.success(t('saved')),
        onError: (error) => toast.error(errorText(error, t('notSaved'))),
      },
    );

  return (
    <div className="flex flex-col gap-4 rounded-lg border border-border p-4">
      <h3 className="text-sm font-semibold">{name}</h3>

      <div className="flex flex-wrap items-end gap-2">
        <div className="flex min-w-0 flex-1 basis-56 flex-col gap-1">
          <Label htmlFor={`${id}-board`}>{t('fromDashboard')}</Label>
          <select
            id={`${id}-board`}
            className="h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            value={board}
            onChange={(event) => setBoard(event.target.value)}
          >
            <option value="">{t('chooseDashboard')}</option>
            {(boards.data?.items ?? []).map((one) => (
              <option key={one.ulid} value={one.ulid}>
                {one.name}
              </option>
            ))}
          </select>
        </div>
        {board === '' ? (
          <Button variant="outline" disabled>
            {t('bring')}
          </Button>
        ) : (
          <Bring key={board} ulid={board} onTexts={(texts) => add(texts.map(empty))} />
        )}
      </div>

      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : (
        <ul className="flex max-h-[28rem] flex-col divide-y overflow-y-auto rounded-md border">
          {rows.map((row) => (
            <li key={row.source} className="grid items-center gap-2 p-2 sm:grid-cols-2">
              <span className="min-w-0 whitespace-pre-wrap break-words text-sm">{row.source}</span>
              <span className="flex items-center gap-2">
                <Input
                  aria-label={t('translationOf', { text: row.source })}
                  lang={locale}
                  maxLength={LONGEST}
                  value={row.text}
                  onChange={(event) =>
                    setRows((now) =>
                      now.map((one) => (one === row ? { ...one, text: event.target.value } : one)),
                    )
                  }
                />
                <Button
                  size="icon"
                  variant="ghost"
                  aria-label={t('remove', { text: row.source })}
                  onClick={() => setRows((now) => now.filter((one) => one !== row))}
                >
                  <X aria-hidden className="h-4 w-4" />
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}

      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          if (source.trim() === '') return;
          add([empty(source.trim())]);
          setSource('');
        }}
      >
        <div className="flex min-w-0 flex-1 basis-56 flex-col gap-1">
          <Label htmlFor={`${id}-source`}>{t('newText')}</Label>
          <Input
            id={`${id}-source`}
            maxLength={LONGEST}
            value={source}
            onChange={(event) => setSource(event.target.value)}
          />
        </div>
        <Button type="submit" variant="outline" disabled={source.trim() === ''}>
          {t('add')}
        </Button>
      </form>

      <details className="text-sm">
        <summary className="cursor-pointer text-muted-foreground">{t('fromSheet')}</summary>
        <div className="mt-2 flex flex-col items-start gap-2">
          <Label htmlFor={`${id}-sheet`} className="font-normal text-muted-foreground">
            {t('sheetHint')}
          </Label>
          <textarea
            id={`${id}-sheet`}
            className="h-28 w-full rounded-md border border-input bg-background p-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            value={sheet}
            onChange={(event) => setSheet(event.target.value)}
          />
          <Button
            variant="outline"
            disabled={pasted(sheet).length === 0}
            onClick={() => {
              add(pasted(sheet));
              setSheet('');
            }}
          >
            {t('add')}
          </Button>
        </div>
      </details>

      <div className="flex flex-wrap items-center gap-3">
        <Button disabled={save.isPending} onClick={store}>
          {t('common:save')}
        </Button>
        {missing > 0 && (
          <p className="text-xs text-muted-foreground">{t('missing', { count: missing })}</p>
        )}
      </div>
    </div>
  );
}

const empty = (source: string): Translation => ({ source, text: '' });

/** Asks for a dashboard only after somebody chose it. */
function Bring({ ulid, onTexts }: { ulid: string; onTexts: (texts: string[]) => void }) {
  const { t } = useTranslation('translations');
  const dashboard = useDashboard(ulid);
  const version = dashboard.data?.publishedVersion ?? null;
  const cards = usePublishedCards(ulid, version);
  const { isPending } = useDashboardVersion(ulid, version);
  return (
    <Button
      variant="outline"
      disabled={!dashboard.data || (version !== null && isPending)}
      onClick={() => dashboard.data && onTexts(textsOf(dashboard.data, cards))}
    >
      {t('bring')}
    </Button>
  );
}
