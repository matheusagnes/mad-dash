/** /transforms/:ulid/inspect: whether a generated table came out right, without writing SQL. */
import { ArrowDown, ArrowLeft, ArrowRight, Info, TriangleAlert } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router';
import { useSay } from '@/features/lake/lib/say';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import type { Block, ProgressItem } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { ErrorBox } from '../components/ErrorBox';
import { attentionOf, staysWithout, type Attention } from '../lib/attention';
import { useInspection, useTransform } from '../queries';
import type {
  Filled,
  InspectedColumn,
  InspectedJoin,
  InspectedTable,
  Inspection,
  JoinedSide,
  Transform,
} from '../types';
import { Fact } from './TransformsPage';

export function InspectPage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  const made = useTransform(ulid);
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <header className="flex items-start gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to={`/transforms/${ulid}`}>
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <div className="min-w-0">
          <h1 className="break-words text-xl font-semibold text-foreground">
            {made.data ? t('inspect.title', { table: made.data.label }) : t('inspect.open')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('inspect.subtitle')}</p>
        </div>
      </header>
      {made.isPending && <Skeleton className="h-72" />}
      {made.isError && <ErrorBox error={made.error} retry={made.refetch} />}
      {made.isSuccess &&
        (made.data.publishedAt === null ? (
          <p className="rounded-lg border border-dashed border-border p-6 text-sm text-muted-foreground">
            {t('inspect.notMade')}
          </p>
        ) : (
          <Seen made={made.data} />
        ))}
    </div>
  );
}

function Seen({ made }: { made: Transform }) {
  const { t } = useTranslation('transforms');
  const inspection = useInspection(made);
  if (inspection.isPending) {
    return (
      <div className="flex flex-col gap-3">
        <p role="status" className="text-sm text-muted-foreground">
          {t('inspect.looking')}
        </p>
        <Skeleton className="h-28" />
        <Skeleton className="h-72" />
      </div>
    );
  }
  if (inspection.isError) return <ErrorBox error={inspection.error} retry={inspection.refetch} />;
  const seen = inspection.data;
  const isMissing =
    seen.problem !== null || seen.joins.some(({ unknown }) => unknown?.includes('.'));
  return (
    <>
      <AttentionList all={attentionOf(seen)} />
      <Tables seen={seen} />
      <Joins seen={seen} />
      <Columns seen={seen} />
      {isMissing && (
        <Button
          variant="outline"
          size="sm"
          className="self-start"
          disabled={inspection.isFetching}
          onClick={() => void inspection.refetch()}
        >
          {t('inspect.again')}
        </Button>
      )}
    </>
  );
}

const Section = ({
  title,
  hint,
  children,
}: {
  title: string;
  hint?: string;
  children: ReactNode;
}) => (
  <section className="flex flex-col gap-3">
    <div>
      <h2 className="text-sm font-semibold">{title}</h2>
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
    {children}
  </section>
);

const Note = ({ children }: { children: ReactNode }) => (
  <p className="flex items-start gap-2 rounded-md border border-dashed border-border px-3 py-2 text-xs text-muted-foreground">
    <Info aria-hidden className="mt-0.5 h-3.5 w-3.5 shrink-0" />
    <span className="min-w-0 break-words">{children}</span>
  </p>
);

function AttentionList({ all }: { all: Attention[] }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  if (all.length === 0) return <Note>{t('inspect.attention.none')}</Note>;
  const words = (one: Attention) => {
    switch (one.kind) {
      case 'repeats':
        return t('inspect.attention.repeats', {
          left: one.join.left,
          right: one.join.right,
          rows: say.rows(one.many),
          most: say.count(one.most),
          after: say.rows(one.after),
        });
      case 'noPairs':
        return t('inspect.attention.noPairs', { left: one.join.left, right: one.join.right });
      case 'allEmpty':
        return t('inspect.attention.allEmpty', { column: one.column });
      case 'newer':
        return t('inspect.attention.newer', { table: one.table });
      default:
        return t(`inspect.attention.${one.kind}`);
    }
  };
  return (
    <section
      role="status"
      className="flex flex-col gap-2 rounded-lg border border-amber-500/50 bg-amber-500/10 p-4 text-sm"
    >
      <h2 className="flex items-center gap-2 font-semibold">
        <TriangleAlert
          aria-hidden
          className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400"
        />
        {t('inspect.attention.title')}
      </h2>
      <ul className="flex list-disc flex-col gap-1 pl-5">
        {all.map((one, i) => (
          <li key={i} className="break-words">
            {words(one)}
          </li>
        ))}
      </ul>
    </section>
  );
}

function Tables({ seen }: { seen: Inspection }) {
  const { t } = useTranslation('transforms');
  return (
    <Section title={t('inspect.tables.title')}>
      <div className="flex flex-col items-stretch gap-3 sm:flex-row sm:items-center">
        {seen.query !== 'changed' && (
          <>
            <ul className="grid min-w-0 flex-1 gap-3 md:grid-cols-2">
              {seen.from.map((table) => (
                <TableCard key={table.name} table={table} />
              ))}
              {seen.from.length === 0 && (
                <li className="text-sm text-muted-foreground">{t('inspect.tables.none')}</li>
              )}
            </ul>
            <ArrowRight
              aria-hidden
              className="hidden h-5 w-5 shrink-0 text-muted-foreground sm:block"
            />
            <ArrowDown aria-hidden className="mx-auto h-5 w-5 text-muted-foreground sm:hidden" />
          </>
        )}
        <ul className="min-w-0 sm:w-72 sm:shrink-0">
          <TableCard table={seen.table} isResult />
        </ul>
      </div>
    </Section>
  );
}

function TableCard({ table, isResult }: { table: InspectedTable; isResult?: boolean }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  return (
    <li
      className={`flex flex-col gap-2 rounded-lg border p-4 text-sm ${isResult ? 'border-primary' : 'border-border'}`}
    >
      <div className="min-w-0">
        <p className="break-words font-medium">{table.label}</p>
        <p className="break-words font-mono text-xs text-muted-foreground">{table.name}</p>
      </div>
      <dl className="grid grid-cols-2 gap-2">
        <Fact name={t('rows')} value={table.rows === null ? '—' : say.count(table.rows)} />
        <Fact name={t('inspect.tables.columns')} value={say.count(table.columns)} />
      </dl>
      <p className="text-xs text-muted-foreground">
        {t('last')}: {say.moment(table.publishedAt)}
      </p>
    </li>
  );
}

function Joins({ seen }: { seen: Inspection }) {
  const { t } = useTranslation('transforms');
  if (seen.query !== 'read') return null;
  return (
    <Section
      title={t('inspect.joins.title')}
      hint={seen.joins.length > 0 ? t('inspect.joins.hint') : undefined}
    >
      {seen.joins.length === 0 && seen.otherJoins === 0 && (
        <p className="text-sm text-muted-foreground">{t('inspect.joins.none')}</p>
      )}
      {seen.joins.map((join, i) => (
        <Join key={i} join={join} />
      ))}
      {seen.otherJoins > 0 && <Note>{t('inspect.joins.others', { count: seen.otherJoins })}</Note>}
    </Section>
  );
}

/** Why the numbers of a part are not there, by the code of the error. */
function useWrong() {
  const { t } = useTranslation('transforms');
  const { t: tErrors } = useTranslation('errors');
  return (code: string) =>
    code === 'query.timeout'
      ? t('inspect.slow')
      : tErrors(code, { defaultValue: t('inspect.failed') });
}

function Join({ join }: { join: InspectedJoin }) {
  const { t } = useTranslation('transforms');
  const wrong = useWrong();
  const say = useSay();
  const { found, unknown } = join;
  return (
    <article className="flex flex-col gap-3 rounded-lg border border-border p-4 text-sm">
      <div className="min-w-0">
        <h3 className="break-words font-medium">
          {t(`inspect.joins.kind.${join.kind}`, { left: join.left, right: join.right })}
        </h3>
        {join.on.length > 0 && (
          <p className="break-words font-mono text-xs text-muted-foreground">
            {join.on
              .map(({ left, right }) => `${join.left}.${left} = ${join.right}.${right}`)
              .join(' · ')}
          </p>
        )}
      </div>
      {unknown !== null && (
        <Note>
          {unknown.includes('.')
            ? wrong(unknown)
            : t(`inspect.joins.unknown.${unknown}`, { defaultValue: t('inspect.failed') })}
        </Note>
      )}
      {found && (
        <>
          {found.left.many > 0 && (
            <p className="flex items-start gap-2 rounded-md bg-amber-500/10 px-3 py-2 font-medium">
              <TriangleAlert
                aria-hidden
                className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400"
              />
              <span className="min-w-0 break-words">
                {t('inspect.joins.repeats', {
                  many: say.rows(found.left.many),
                  before: say.rows(found.left.rows),
                  after: say.rows(found.after),
                })}
              </span>
            </p>
          )}
          <div className="grid gap-4 md:grid-cols-2">
            <Side name={join.left} side={found.left} stays={staysWithout(join.kind, 'left')} />
            <Side name={join.right} side={found.right} stays={staysWithout(join.kind, 'right')} />
          </div>
          <p className="text-xs text-muted-foreground">
            {t('inspect.joins.after', { rows: say.rows(found.after) })}
            {found.oneIn > 1 && ` ${t('inspect.joins.sampled', { count: found.oneIn })}`}
          </p>
        </>
      )}
    </article>
  );
}

const useShare = () => {
  const { i18n } = useTranslation();
  const say = useSay();
  const percent = new Intl.NumberFormat(i18n.language, {
    style: 'percent',
    maximumFractionDigits: 1,
  });
  return {
    percent: (value: number) => percent.format(value / 100),
    of: (part: number, all: number) =>
      `${say.count(part)} · ${percent.format(all === 0 ? 0 : part / all)}`,
  };
};

function Side({ name, side, stays }: { name: string; side: JoinedSide; stays: boolean }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const share = useShare();
  const item = (label: string, rows: number, tone?: ProgressItem['tone']): ProgressItem => ({
    label,
    value: rows,
    max: Math.max(1, side.rows),
    sub: share.of(rows, side.rows),
    tone,
  });
  const alone = side.rows - side.empty - side.matched;
  const block: Block = {
    type: 'progress',
    items: [
      item(t('inspect.joins.matched'), side.matched),
      item(t(stays ? 'inspect.joins.aloneStays' : 'inspect.joins.aloneLeaves'), alone, 'warn'),
      ...(side.empty > 0 ? [item(t('inspect.joins.empty'), side.empty, 'neutral')] : []),
    ],
  };
  return (
    <div className="min-w-0">
      <p className="break-words text-xs text-muted-foreground">
        <span className="font-medium text-foreground">{name}</span> · {say.rows(side.rows)}
        {side.most > 1 && ` · ${t('inspect.joins.most', { most: say.count(side.most) })}`}
      </p>
      <div className="cell-block md-blocks">
        <BlockRenderer block={block} />
      </div>
    </div>
  );
}

function Columns({ seen }: { seen: Inspection }) {
  const { t } = useTranslation('transforms');
  const wrong = useWrong();
  const say = useSay();
  return (
    <Section title={t('inspect.columns.title')}>
      {seen.problem !== null && <Note>{wrong(seen.problem)}</Note>}
      {seen.sampledRows !== null && (
        <Note>{t('inspect.columns.sampled', { rows: say.count(seen.sampledRows) })}</Note>
      )}
      <ul className="grid gap-3 md:grid-cols-2">
        {seen.columns.map((column) => (
          <Column key={column.name} column={column} />
        ))}
      </ul>
      {seen.moreColumns > 0 && (
        <Note>{t('inspect.columns.more', { count: seen.moreColumns })}</Note>
      )}
      {seen.hiddenColumns > 0 && (
        <Note>{t('inspect.columns.hidden', { count: seen.hiddenColumns })}</Note>
      )}
    </Section>
  );
}

function useValue(type: string) {
  const { i18n } = useTranslation();
  return (value: string | number | null) => {
    if (value === null) return '—';
    if (type === 'number') {
      const number = Number(value);
      // A number with more digits than this one can hold stays as the database wrote it.
      return Number.isFinite(number) && String(value).length <= 15
        ? new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 6 }).format(number)
        : String(value);
    }
    if (type === 'date' || type === 'datetime') {
      const at = new Date(
        `${String(value).slice(0, 19).replace(' ', 'T')}${type === 'date' ? 'T00:00:00' : ''}Z`,
      );
      if (Number.isNaN(at.getTime())) return String(value);
      return new Intl.DateTimeFormat(i18n.language, {
        dateStyle: 'short',
        ...(type === 'datetime' && { timeStyle: 'short' }),
        timeZone: 'UTC',
      }).format(at);
    }
    return String(value);
  };
}

function Column({ column }: { column: InspectedColumn }) {
  const { t } = useTranslation('transforms');
  const { t: tBrowse } = useTranslation('browse');
  const share = useShare();
  const value = useValue(column.type);
  const compact = useCompact(column.type);
  const { origin } = column;
  return (
    <li className="flex min-w-0 flex-col gap-3 rounded-lg border border-border p-4 text-sm">
      <div className="flex flex-wrap items-baseline gap-x-2">
        <h3 className="min-w-0 break-words font-medium">{column.name}</h3>
        <span className="text-xs text-muted-foreground">
          {tBrowse(`types.${column.type}`, { defaultValue: column.type })}
        </span>
      </div>
      <FilledFacts filled={column} type={column.type} />
      {column.spread.length > 0 && (
        <div className="cell-block md-blocks h-32 min-w-0">
          <BlockRenderer
            block={{
              type: 'bar',
              histogram: true,
              showValues: false,
              data: column.spread.map(({ from, to, rows }) => ({
                label: `${compact(from)} – ${compact(to)}`,
                value: rows,
              })),
            }}
          />
        </div>
      )}
      {column.common.length > 0 && (
        <div className="cell-block md-blocks">
          <BlockRenderer
            block={{
              type: 'progress',
              items: column.common.map(({ value: one, rows }) => ({
                label: one === '' ? t('inspect.columns.blank') : value(one),
                value: rows,
                max: Math.max(1, column.rows),
                sub: share.of(rows, column.rows),
              })),
            }}
          />
        </div>
      )}
      {origin && (
        <div className="flex flex-col gap-1 border-t border-border pt-3">
          <p className="break-words text-xs text-muted-foreground">
            {t('inspect.columns.origin')}{' '}
            <span className="font-mono text-foreground">
              {origin.table}.{origin.column}
            </span>
          </p>
          {origin.filled ? (
            <FilledFacts filled={origin.filled} type={column.type} />
          ) : (
            <p className="text-xs text-muted-foreground">{t('inspect.columns.originUnread')}</p>
          )}
        </div>
      )}
    </li>
  );
}

function useCompact(type: string) {
  const { i18n } = useTranslation();
  const value = useValue(type);
  return (one: string | number) =>
    typeof one === 'number'
      ? new Intl.NumberFormat(i18n.language, {
          notation: 'compact',
          maximumSignificantDigits: 3,
        }).format(one)
      : value(one);
}

function FilledFacts({ filled, type }: { filled: Filled; type: string }) {
  const { t } = useTranslation('transforms');
  const say = useSay();
  const share = useShare();
  const value = useValue(type);
  return (
    <dl className="grid grid-cols-2 gap-2">
      <Fact name={t('inspect.columns.empty')} value={share.percent(filled.emptyPercent)} />
      <Fact name={t('inspect.columns.distinct')} value={say.count(filled.distinct)} />
      {filled.min !== null && <Fact name={t('inspect.columns.min')} value={value(filled.min)} />}
      {filled.max !== null && <Fact name={t('inspect.columns.max')} value={value(filled.max)} />}
    </dl>
  );
}
