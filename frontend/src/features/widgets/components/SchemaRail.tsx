/**
 * Left rail — datasource picker + schema explorer. Clicking a table or a
 * column inserts its identifier into the SQL editor at the cursor.
 */
import { useMemo, useState } from 'react';
import { ChevronDown, ChevronRight, Database, KeyRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useDatasources } from '@/features/datasources/queries';
import { useBuilderSchema } from '../queries';
import { Input } from '@/shared/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';

interface Props {
  dataSourceUlid: string | null;
  onSelectDataSource: (ulid: string) => void;
  onInsert: (text: string) => void;
}

export function SchemaRail({ dataSourceUlid, onSelectDataSource, onInsert }: Props) {
  const { t } = useTranslation('builder');
  const datasources = useDatasources();
  const schema = useBuilderSchema(dataSourceUlid);
  const [filter, setFilter] = useState('');
  const [open, setOpen] = useState<Record<string, boolean>>({});

  const tables = useMemo(() => {
    const all = schema.data?.schema.tables ?? [];
    const q = filter.trim().toLowerCase();
    if (!q) return all;
    return all
      .map((table) => {
        const cols = table.columns.filter((c) => c.name.toLowerCase().includes(q));
        if (table.name.toLowerCase().includes(q)) return table;
        return cols.length > 0 ? { ...table, columns: cols } : null;
      })
      .filter((table): table is NonNullable<typeof table> => table !== null);
  }, [schema.data, filter]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-2">
      <Select value={dataSourceUlid ?? ''} onValueChange={onSelectDataSource}>
        <SelectTrigger aria-label={t('rail.datasource')}>
          <Database aria-hidden className="mr-1 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          <SelectValue placeholder={t('rail.pickDatasource')} />
        </SelectTrigger>
        <SelectContent>
          {(datasources.data ?? []).map((ds) => (
            <SelectItem key={ds.ulid} value={ds.ulid}>
              {ds.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      {dataSourceUlid !== null && (
        <>
          <Input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={t('rail.filter')}
            className="h-8"
          />
          <div className="min-h-0 flex-1 overflow-y-auto pr-1 text-sm">
            {schema.isPending && (
              <div className="flex flex-col gap-2" aria-hidden>
                <Skeleton className="h-5" />
                <Skeleton className="h-5" />
                <Skeleton className="h-5" />
              </div>
            )}
            {schema.isError && (
              <p className="text-xs text-destructive">{t('rail.schemaError')}</p>
            )}
            {tables.map((table) => {
              const expanded = open[table.name] ?? filter.trim() !== '';
              return (
                <div key={table.name}>
                  <div className="flex items-center gap-0.5">
                    <button
                      type="button"
                      aria-label={expanded ? t('rail.collapse') : t('rail.expand')}
                      aria-expanded={expanded}
                      onClick={() => setOpen((o) => ({ ...o, [table.name]: !expanded }))}
                      className="rounded p-0.5 text-muted-foreground hover:bg-muted"
                    >
                      {expanded ? (
                        <ChevronDown aria-hidden className="h-3.5 w-3.5" />
                      ) : (
                        <ChevronRight aria-hidden className="h-3.5 w-3.5" />
                      )}
                    </button>
                    <button
                      type="button"
                      onClick={() => onInsert(table.name)}
                      className="flex-1 truncate rounded px-1 py-0.5 text-left font-medium hover:bg-muted"
                      title={t('rail.insert', { name: table.name })}
                    >
                      {table.name}
                      {table.type === 'view' && (
                        <span className="ml-1 text-[10px] text-muted-foreground">view</span>
                      )}
                    </button>
                  </div>
                  {expanded &&
                    table.columns.map((col) => (
                      <button
                        key={col.name}
                        type="button"
                        onClick={() => onInsert(col.name)}
                        className="flex w-full items-center gap-1.5 truncate rounded py-0.5 pl-7 pr-1 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
                        title={`${col.type}${col.isPrimary ? ' · PK' : ''}`}
                      >
                        {col.isPrimary && <KeyRound aria-hidden className="h-2.5 w-2.5" />}
                        <span className="truncate">{col.name}</span>
                        <span className="ml-auto text-[10px]">{col.type}</span>
                      </button>
                    ))}
                </div>
              );
            })}
            {schema.isSuccess && tables.length === 0 && (
              <p className="text-xs text-muted-foreground">{t('rail.noTables')}</p>
            )}
          </div>
        </>
      )}
    </div>
  );
}
