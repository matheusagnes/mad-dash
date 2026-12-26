/** /dictionary — what each column of a table is, with questions to begin from. */
import { ArrowLeft, KeyRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useSearchParams } from 'react-router';
import { questionHref } from '@/features/explore/lib/links';
import { LineagePanel } from '@/features/lineage/components/LineagePanel';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { readyQuestions } from './lib/ready-questions';
import { useTableDictionary } from './queries';
import type { TableDictionary } from './types';

export const dictionaryHref = (datasource: string, table: string) =>
  `/dictionary?${new URLSearchParams({ datasource, table }).toString()}`;

function ReadyQuestions({ dictionary, table }: { dictionary: TableDictionary; table: string }) {
  const { t } = useTranslation('browse');
  const questions = readyQuestions(table, dictionary.columns);
  if (questions.length === 0) return null;
  return (
    <section aria-labelledby="dictionary-questions" className="flex flex-col gap-3">
      <h2 id="dictionary-questions" className="text-base font-semibold">
        {t('dictionary.questions')}
      </h2>
      <ul className="flex flex-wrap gap-2">
        {questions.map(({ key, names, steps, viz }) => (
          <li key={key}>
            <Button
              variant="outline"
              size="sm"
              asChild
              className="h-auto whitespace-normal py-1.5 text-left"
            >
              <Link
                to={questionHref(
                  { kind: 'table', dataSourceUlid: dictionary.table.dataSource.ulid, table },
                  steps,
                  viz,
                )}
              >
                {t(`dictionary.ready.${key}`, names)}
              </Link>
            </Button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Opened({ dictionary }: { dictionary: TableDictionary }) {
  const { t } = useTranslation('browse');
  const { t: tMetadata } = useTranslation('metadata');
  const { t: tModels } = useTranslation('models');
  const { role } = useCurrentRole();
  const { table, owner, columns } = dictionary;
  return (
    <>
      <header className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="break-words text-xl font-semibold">{table.displayName ?? table.name}</h1>
          {table.kind && <Badge variant="outline">{tMetadata(`kinds.${table.kind}`)}</Badge>}
          {table.internal && <Badge variant="outline">{tMetadata('table.internal')}</Badge>}
        </div>
        {table.description && <p className="break-words text-sm">{table.description}</p>}
        <p className="break-words text-sm text-muted-foreground">
          {[
            table.displayName && table.name,
            table.dataSource.name,
            owner && t('dictionary.owner', { name: owner.name }),
          ]
            .filter(Boolean)
            .join(' · ')}
        </p>
      </header>
      {/* Whoever only reads asks through the models, which are listed below. */}
      {role !== null && role !== 'viewer' && (
        <ReadyQuestions dictionary={dictionary} table={table.name} />
      )}
      <section aria-labelledby="dictionary-columns" className="flex flex-col gap-3">
        <h2 id="dictionary-columns" className="text-base font-semibold">
          {t('dictionary.columns')}
        </h2>
        <ul className="divide-y divide-border rounded-lg border border-border">
          {columns.map((column) => (
            <li key={column.name} className="flex flex-wrap items-start gap-2 px-4 py-3">
              <div className="min-w-0 flex-1 basis-56 text-sm">
                <p className="flex items-center gap-1.5 break-words font-medium">
                  {column.label}
                  {column.isPrimary && (
                    <KeyRound
                      role="img"
                      aria-label={t('dictionary.key')}
                      className="h-3.5 w-3.5 shrink-0 text-muted-foreground"
                    />
                  )}
                </p>
                {column.description && <p className="mt-1 break-words">{column.description}</p>}
                <p className="mt-0.5 break-words font-mono text-xs text-muted-foreground">
                  {column.name} · {column.nativeType}
                </p>
                {column.fk && (
                  <Link
                    to={dictionaryHref(table.dataSource.ulid ?? '', column.fk.table)}
                    className="mt-1 inline-block break-words text-xs text-primary hover:underline"
                  >
                    {t('dictionary.pointsTo', { table: column.fk.table })}
                  </Link>
                )}
              </div>
              {column.notAdditive && <Badge variant="outline">{t('dictionary.notAdditive')}</Badge>}
              <Badge variant="secondary">{tModels(`types.${column.type}`)}</Badge>
            </li>
          ))}
        </ul>
      </section>
      <LineagePanel node={`table:${table.dataSource.ulid}:${table.name.toLowerCase()}`} />
    </>
  );
}

export function DictionaryPage() {
  const { t } = useTranslation('browse');
  const [params] = useSearchParams();
  const datasource = params.get('datasource') ?? '';
  const table = params.get('table') ?? '';
  const query = useTableDictionary({ datasource, table });
  if (!datasource || !table) return <Navigate to="/browse" replace />;
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <Button variant="ghost" size="sm" asChild className="self-start">
        <Link to={`/browse?${new URLSearchParams({ datasource, table }).toString()}`}>
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('nav')}
        </Link>
      </Button>
      {!query.data && <h1 className="break-words text-xl font-semibold">{table}</h1>}
      {query.isPending && <Skeleton className="h-64 w-full" />}
      {query.isError && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{errorText(query.error)}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.data && <Opened dictionary={query.data} />}
    </div>
  );
}
