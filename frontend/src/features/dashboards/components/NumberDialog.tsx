/** Chooses a number of a question, or a sentence that is ready, to go in a text. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { errorText } from '@/lib/error-text';
import { figureParams } from '@/shared/notes/figures';
import { Markdown } from '@/shared/notes/Markdown';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { useEditorStore } from '../editor-store';
import { figureKey, sentencesOf } from '../lib/figures';
import { isWidgetItem } from '../lib/layout';
import { markdownClasses } from '../lib/markdown-classes';
import { useNumbersOf, useOwnWidgets, useWidgetLibrary, useWidgetsOf } from '../queries';
import type { DashboardFilterDef, FigureSeries, WidgetSummary } from '../types';

interface Props {
  dashUlid: string;
  filterDefs: DashboardFilterDef[];
  onInsert: (text: string) => void;
  onClose: () => void;
}

const choice =
  'w-full rounded-md border px-3 py-2 text-left text-sm transition-colors hover:border-primary/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function NumberDialog({ dashUlid, filterDefs, onInsert, onClose }: Props) {
  const { t, i18n } = useTranslation('documents');
  const [search, setSearch] = useState('');
  const [chosen, setChosen] = useState<WidgetSummary | null>(null);
  const values = useEditorStore((s) => s.filterValues);
  const items = useEditorStore((s) => s.draftLayout) ?? [];
  const figures = useEditorStore((s) => s.draftWords.figures) ?? [];
  const cite = useEditorStore((s) => s.cite);

  // First the questions that are here already.
  const here = useWidgetsOf(
    [
      ...items.filter(isWidgetItem).map((item) => item.widget),
      ...figures.map((figure) => figure.widget),
    ],
    true,
  );
  const own = useOwnWidgets(dashUlid, search, true);
  const library = useWidgetLibrary(search, true);
  const wanted = search.trim().toLowerCase();
  const widgets = [
    ...new Map(
      [
        ...(here.data ?? []).filter(({ name }) => name.toLowerCase().includes(wanted)),
        ...(own.data ?? []),
        ...(library.data ?? []),
      ].map((widget) => [widget.ulid, widget]),
    ).values(),
  ];

  const numbers = useNumbersOf(
    chosen?.ulid ?? '',
    dashUlid,
    figureParams(filterDefs, values, i18n.language),
  );
  const templates = t('sentences', { returnObjects: true }) as string[];
  const insert = (text: (key: string) => string) => {
    if (!chosen) return;
    onInsert(text(cite(chosen.ulid, chosen.name)));
    onClose();
  };
  /** Only to show them: the question gets its name when something of it goes in the text. */
  const key =
    figures.find((one) => one.widget === chosen?.ulid)?.key ??
    figureKey(chosen?.name ?? '', figures);
  const sentences = sentencesOf(templates, numbers.data ?? [], key);

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[90vh] max-w-4xl flex-col overflow-hidden">
        <DialogHeader>
          <DialogTitle>{t('number.title')}</DialogTitle>
          <DialogDescription>{t('number.description')}</DialogDescription>
        </DialogHeader>
        <div className="grid min-h-0 flex-1 gap-4 overflow-y-auto sm:grid-cols-[14rem_1fr]">
          <div className="flex min-h-0 flex-col gap-2">
            <Input
              aria-label={t('number.search')}
              placeholder={t('number.search')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <ul className="max-h-40 space-y-1 overflow-y-auto sm:max-h-[60vh]">
              {widgets.map((widget) => (
                <li key={widget.ulid}>
                  <button
                    type="button"
                    aria-pressed={chosen?.ulid === widget.ulid}
                    className={cn(
                      choice,
                      'truncate',
                      chosen?.ulid === widget.ulid && 'border-primary bg-accent',
                    )}
                    onClick={() => setChosen(widget)}
                  >
                    {widget.name}
                  </button>
                </li>
              ))}
            </ul>
          </div>
          <div className="min-h-40 min-w-0 space-y-4" aria-live="polite">
            {!chosen && <p className="text-sm text-muted-foreground">{t('number.choose')}</p>}
            {chosen && numbers.isPending && <Skeleton className="h-40" />}
            {numbers.isError && (
              <p role="alert" className="text-sm text-destructive">
                {errorText(numbers.error)}
              </p>
            )}
            {numbers.data?.length === 0 && (
              <p className="text-sm text-muted-foreground">{t('number.none')}</p>
            )}
            {sentences.length > 0 && (
              <section aria-label={t('number.sentences')}>
                <h3 className="mb-2 text-xs font-semibold text-muted-foreground">
                  {t('number.sentences')}
                </h3>
                <ul className="space-y-1.5">
                  {sentences.map((sentence) => (
                    <li key={sentence.text}>
                      <button
                        type="button"
                        className={cn(choice, 'space-y-1')}
                        onClick={() => insert(() => sentence.text)}
                      >
                        <Markdown text={sentence.preview} classes={markdownClasses} />
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {numbers.data?.map((series) => (
              <Numbers
                key={series.key}
                series={series}
                onChoose={(name) => insert((of) => `{{${of}.${name}}}`)}
              />
            ))}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

const NAMES = ['name', 'value', 'total', 'average', 'max', 'min', 'last', 'first', 'change'];

function inOrder({ key, figures }: FigureSeries): [string, string][] {
  const place = (name: string) => {
    const [first, ...rest] = name.slice(key.length + 1).split('.');
    const at = NAMES.indexOf(first);
    return (at < 0 ? NAMES.length + Number(first.slice(1)) : at) + (rest.length > 0 ? 0.5 : 0);
  };
  return Object.entries(figures).sort(([a], [b]) => place(a) - place(b));
}

function Numbers({ series, onChoose }: { series: FigureSeries; onChoose: (name: string) => void }) {
  const { t } = useTranslation('documents');
  /** "s1.max.at" is "The day or group of the largest". */
  const label = (name: string) => {
    const short = name.slice(series.key.length + 1);
    const point = /^p(\d+)(\.at)?$/.exec(short);
    if (point) return t(point[2] ? 'names.pointAt' : 'names.point', { n: point[1] });
    return t(`names.${short.replace('.', '_')}`);
  };
  return (
    <section aria-label={series.metric}>
      <h3 className="mb-2 text-xs font-semibold text-muted-foreground">{series.metric}</h3>
      <ul className="grid gap-1.5 sm:grid-cols-2">
        {inOrder(series).map(([name, value]) => (
          <li key={name}>
            <button type="button" className={choice} onClick={() => onChoose(name)}>
              <span className="block truncate text-xs text-muted-foreground">{label(name)}</span>
              <span className="block truncate font-medium">{value}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
