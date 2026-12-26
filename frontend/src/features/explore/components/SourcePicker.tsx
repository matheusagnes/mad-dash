/**
 * What the question reads from: a saved model, the answer to a saved question,
 * or a raw table of a connection. All of them land on the same question shape — the table case is what
 * makes "I just connected a database, let me look at it" a two-click move
 * instead of a modelling project.
 */
import { useState } from 'react';
import { Boxes, Cable, ChartColumn, Table2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useReadableDatasets } from '@/features/datasets/queries';
import { askable, useDatasources } from '@/features/datasources/queries';
import { useWidgets } from '@/features/widgets/queries';
import { useExploreSchema } from '../queries';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { isExplorableTable } from '../lib/catalog';
import type { ExploreSource } from '../types';

function ModelList({ onPick, hint }: { onPick: (source: ExploreSource) => void; hint?: string }) {
  const { t } = useTranslation('explore');
  const query = useReadableDatasets();

  if (query.isPending) return <Skeleton className="h-24" />;
  const models = query.data ?? [];
  if (models.length === 0) {
    return (
      <EmptyState
        icon={Boxes}
        title={t('source.noModels')}
        description={hint ?? t('source.noModelsHint')}
      />
    );
  }

  return (
    <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
      {models.map((model) => (
        <li key={model.ulid}>
          <button
            type="button"
            onClick={() =>
              onPick({
                kind: 'dataset',
                datasetUlid: model.ulid,
                dataSourceUlid: null,
                table: null,
              })
            }
            className="flex w-full flex-col items-start gap-0.5 rounded-md border border-border p-3 text-left transition-colors hover:border-primary hover:bg-accent"
          >
            <span className="flex items-center gap-2 text-sm font-medium">
              <Boxes aria-hidden className="h-4 w-4 text-muted-foreground" />
              {model.name}
            </span>
            <span className="truncate text-xs text-muted-foreground">
              {model.dataSource?.name ?? ''}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/** The answers that somebody saved. What cannot be read by another question says so when asked. */
function QuestionList({ onPick }: { onPick: (source: ExploreSource) => void }) {
  const { t } = useTranslation('explore');
  const [search, setSearch] = useState('');
  const query = useWidgets({ perPage: 100, search });

  if (query.isPending) return <Skeleton className="h-24" />;
  const questions = (query.data?.widgets ?? []).filter(
    (one) => !one.unreadable && one.kind !== 'pivot',
  );
  if (questions.length === 0 && search === '')
    return (
      <EmptyState
        icon={ChartColumn}
        title={t('source.noQuestions')}
        description={t('source.noQuestionsHint')}
      />
    );

  return (
    <div className="flex flex-col gap-3">
      <Input
        type="search"
        value={search}
        onChange={(event) => setSearch(event.target.value)}
        aria-label={t('source.searchQuestions')}
        placeholder={t('source.searchQuestions')}
        className="max-w-sm"
      />
      {questions.length === 0 && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('join.nothingSaved')}
        </p>
      )}
      <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {questions.map((one) => (
          <li key={one.ulid}>
            <button
              type="button"
              onClick={() =>
                onPick({
                  kind: 'question',
                  datasetUlid: null,
                  dataSourceUlid: one.dataSource?.ulid ?? null,
                  table: null,
                  questionUlid: one.ulid,
                })
              }
              className="flex w-full min-w-0 flex-col items-start gap-0.5 rounded-md border border-border p-3 text-left transition-colors hover:border-primary hover:bg-accent"
            >
              <span className="flex max-w-full items-center gap-2 text-sm font-medium">
                <ChartColumn aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
                <span className="truncate">{one.name}</span>
              </span>
              <span className="max-w-full truncate text-xs text-muted-foreground">
                {one.dataSource?.name ?? ''}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

function TableList({ onPick }: { onPick: (source: ExploreSource) => void }) {
  const { t } = useTranslation('explore');
  const connections = useDatasources();
  const [chosen, setChosen] = useState<string | null>(null);
  const items = askable(connections.data, 'builder');
  const dataSourceUlid = chosen ?? (items.length === 1 ? items[0].ulid : null);
  const schema = useExploreSchema(dataSourceUlid);

  if (connections.isPending) return <Skeleton className="h-24" />;
  if (items.length === 0) {
    return (
      <EmptyState
        icon={Cable}
        title={t('source.noConnections')}
        description={t('source.noConnectionsHint')}
        action={
          <Button asChild>
            <Link to="/connections/new">{t('browse:empty.action')}</Link>
          </Button>
        }
      />
    );
  }

  const tables = (schema.data?.schema.tables ?? []).filter(isExplorableTable);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap gap-2">
        {items.map((connection) => (
          <Button
            key={connection.ulid}
            type="button"
            size="sm"
            variant={connection.ulid === dataSourceUlid ? 'default' : 'outline'}
            onClick={() => setChosen(connection.ulid)}
          >
            <Cable aria-hidden className="h-4 w-4" />
            {connection.name}
          </Button>
        ))}
      </div>

      {dataSourceUlid === null ? (
        <p className="text-sm text-muted-foreground">{t('source.pickConnection')}</p>
      ) : schema.isPending ? (
        <Skeleton className="h-24" />
      ) : tables.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('source.noTables')}</p>
      ) : (
        <ul className="grid gap-2 sm:grid-cols-3 lg:grid-cols-4">
          {tables.map((table) => (
            <li key={table.name}>
              <button
                type="button"
                onClick={() =>
                  onPick({
                    kind: 'table',
                    datasetUlid: null,
                    dataSourceUlid,
                    table: table.name,
                  })
                }
                className="flex w-full items-center gap-2 rounded-md border border-border p-2 text-left text-sm transition-colors hover:border-primary hover:bg-accent"
              >
                <Table2 aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
                <span className="truncate">{table.name}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function SourcePicker({
  tables,
  onPick,
}: {
  /** Whether the person may also ask a table of a connection, without a model. */
  tables: boolean;
  onPick: (source: ExploreSource) => void;
}) {
  const { t } = useTranslation('explore');
  const models = useReadableDatasets();
  const [chosenTab, setChosenTab] = useState<string | null>(null);
  const activeTab =
    chosenTab ?? (tables && models.isSuccess && models.data.length === 0 ? 'tables' : 'models');

  return (
    <div className="flex flex-col gap-4">
      <div>
        <h1 className="text-lg font-semibold">{t('source.title')}</h1>
        <p className="text-sm text-muted-foreground">
          {t(tables ? 'source.subtitle' : 'source.readerSubtitle')}
        </p>
      </div>
      <Tabs value={activeTab} onValueChange={setChosenTab}>
        <TabsList className="self-start">
          <TabsTrigger value="models">{t('source.models')}</TabsTrigger>
          <TabsTrigger value="questions">{t('source.questions')}</TabsTrigger>
          {tables && <TabsTrigger value="tables">{t('source.tables')}</TabsTrigger>}
        </TabsList>
        <TabsContent value="models" className="pt-3">
          <ModelList onPick={onPick} hint={tables ? undefined : t('source.readerNoModels')} />
        </TabsContent>
        <TabsContent value="questions" className="pt-3">
          <QuestionList onPick={onPick} />
        </TabsContent>
        {tables && (
          <TabsContent value="tables" className="pt-3">
            <TableList onPick={onPick} />
          </TabsContent>
        )}
      </Tabs>
    </div>
  );
}
