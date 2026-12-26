/**
 * The models and the saved questions that the SQL reads by a `:name`, as if they were tables.
 * The server puts each one in with the rules of whoever asks.
 */
import { useState } from 'react';
import { Boxes, ChartColumn, Plus, TriangleAlert, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useReadableDatasets } from '@/features/datasets/queries';
import { useQuestionSource } from '@/features/explore/queries';
import { Button } from '@/shared/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/shared/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { useBuilderStore } from '../../builder-store';
import { extractPlaceholders } from '../../lib/sql-params';
import { useWidgets } from '../../queries';
import type { SqlRead } from '../../types';

const MAX_READS = 10;

/** A name for the SQL out of the one that people gave, that nothing else has. */
export function readName(called: string, taken: string[]): string {
  const plain =
    called
      .normalize('NFD')
      .replace(/\p{M}/gu, '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^_+|_+$/g, '')
      .replace(/^(?=\d)/, 'm_')
      .slice(0, 40) || 'source';
  let name = plain;
  for (let n = 2; taken.includes(name); n++) name = `${plain}_${n}`;
  return name;
}

function Read({
  read,
  isUsed,
  onInsert,
  onRemove,
}: {
  read: SqlRead;
  isUsed: boolean;
  onInsert: (text: string) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('sql');
  const { name, ...source } = read;
  const described = useQuestionSource(source, null);
  const Icon = source.model ? Boxes : ChartColumn;
  return (
    <li className="flex flex-col gap-1.5 rounded-md border border-border p-2">
      <div className="flex items-center gap-2">
        <Icon aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1">
          <button
            type="button"
            className="block max-w-full truncate font-mono text-xs font-semibold hover:underline"
            aria-label={t('reads.insert', { name: `:${name}` })}
            onClick={() => onInsert(`:${name}`)}
          >
            :{name}
          </button>
          <p className="truncate text-xs text-muted-foreground">{described.data?.name}</p>
        </div>
        <Button
          variant="ghost"
          size="icon"
          className="h-6 w-6"
          aria-label={t('reads.remove', { name: `:${name}` })}
          onClick={onRemove}
        >
          <X aria-hidden className="h-3.5 w-3.5" />
        </Button>
      </div>
      {described.isError && (
        <p role="alert" className="text-xs text-destructive">
          {t('reads.gone')}
        </p>
      )}
      {!isUsed && (
        <p className="flex items-center gap-1 text-xs text-amber-700 dark:text-amber-400">
          <TriangleAlert aria-hidden className="h-3 w-3 shrink-0" />
          {t('reads.unused', { name: `:${name}` })}
        </p>
      )}
      {described.data && (
        <details className="text-xs">
          <summary className="cursor-pointer text-muted-foreground">
            {t('reads.columns', { count: described.data.fields.length })}
          </summary>
          <div className="flex flex-wrap gap-1 pt-1.5">
            {described.data.fields.map((field) => (
              <button
                key={field.name}
                type="button"
                title={field.label}
                onClick={() => onInsert(field.name)}
                className="max-w-full truncate rounded border border-border px-1.5 py-0.5 font-mono hover:bg-muted"
              >
                {field.name}
              </button>
            ))}
          </div>
        </details>
      )}
    </li>
  );
}

export function SqlReads({
  engine,
  onInsert,
}: {
  engine: string | null;
  onInsert: (text: string) => void;
}) {
  const { t } = useTranslation('sql');
  const { t: tExplore } = useTranslation('explore');
  const { dataSourceUlid, params, sql } = useBuilderStore((s) => s.draft);
  const widgetUlid = useBuilderStore((s) => s.widgetUlid);
  const setReads = useBuilderStore((s) => s.setReads);
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const models = useReadableDatasets();
  const questions = useWidgets({ perPage: 100, search });
  const used = extractPlaceholders(sql.text, engine);

  if (dataSourceUlid === null) return null;

  const add = (source: Omit<SqlRead, 'name'>, called: string) => {
    const name = readName(called, [
      ...sql.reads.map((read) => read.name),
      ...params.map((param) => param.name),
    ]);
    setReads([...sql.reads, { name, ...source }]);
    onInsert(`:${name}`);
    setOpen(false);
    setSearch('');
  };
  const isThere = (ulid: string) =>
    sql.reads.some((read) => read.model === ulid || read.widget === ulid);

  return (
    <section
      aria-label={t('reads.title')}
      className="flex flex-col gap-2 border-t border-border pt-3"
    >
      <h3 className="text-sm font-medium">{t('reads.title')}</h3>
      <p className="text-xs text-muted-foreground">{t('reads.hint')}</p>
      {sql.reads.length > 0 && (
        <ul className="flex flex-col gap-2">
          {sql.reads.map((read) => (
            <Read
              key={read.name}
              read={read}
              isUsed={used.includes(read.name)}
              onInsert={onInsert}
              onRemove={() => setReads(sql.reads.filter((one) => one !== read))}
            />
          ))}
        </ul>
      )}
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="self-start"
            disabled={sql.reads.length >= MAX_READS}
          >
            <Plus aria-hidden className="h-4 w-4" />
            {t('reads.add')}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-80 p-0" align="start">
          <Command
            filter={(_value, typed, words) =>
              words?.some((word) => word.toLowerCase().includes(typed.toLowerCase())) ? 1 : 0
            }
          >
            <CommandInput
              value={search}
              onValueChange={setSearch}
              placeholder={t('reads.search')}
            />
            <CommandList className="max-h-72">
              <CommandEmpty>{t('reads.nothing')}</CommandEmpty>
              <CommandGroup heading={tExplore('source.models')}>
                {(models.data ?? [])
                  .filter((model) => model.dataSource.ulid === dataSourceUlid)
                  .filter((model) => !isThere(model.ulid))
                  .map((model) => (
                    <CommandItem
                      key={model.ulid}
                      value={model.ulid}
                      keywords={[model.name]}
                      onSelect={() => add({ model: model.ulid }, model.name)}
                    >
                      <Boxes aria-hidden className="mr-2 h-4 w-4 shrink-0 text-muted-foreground" />
                      <span className="truncate">{model.name}</span>
                    </CommandItem>
                  ))}
              </CommandGroup>
              <CommandGroup heading={tExplore('source.questions')}>
                {(questions.data?.widgets ?? [])
                  .filter((one) => one.dataSource?.ulid === dataSourceUlid && !one.unreadable)
                  .filter((one) => one.kind !== 'pivot' && one.ulid !== widgetUlid)
                  .filter((one) => !isThere(one.ulid))
                  .map((one) => (
                    <CommandItem
                      key={one.ulid}
                      value={one.ulid}
                      keywords={[one.name]}
                      onSelect={() => add({ widget: one.ulid }, one.name)}
                    >
                      <ChartColumn
                        aria-hidden
                        className="mr-2 h-4 w-4 shrink-0 text-muted-foreground"
                      />
                      <span className="truncate">{one.name}</span>
                    </CommandItem>
                  ))}
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </section>
  );
}
