/**
 * Tables tab — left: the datasource schema tables with search; right: the
 * chosen model tables with an editable alias (controlled by the store, so
 * invalid identifier keystrokes are simply rejected), a primary badge on the
 * first table and the fan-out KEY picker. Removing a table cascades in the
 * store (joins, its column fields and metrics referencing dropped fields).
 *
 * The key is the column set that identifies one row of the table; it is what
 * lets the compiler aggregate over deduplicated rows across a to-many join
 * instead of double counting. The introspected primary key is offered as the
 * default choice, and applied automatically when a table is added — a
 * suggestion the user can always change or clear.
 */
import { KeyRound, Plus, Table2, Trash2 } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { SchemaTable } from '@/features/datasources/types';
import {
  columnDisplayName,
  tableLabel,
  visibleColumns,
  visibleTables,
} from '@/features/metadata/lib/labels';
import type { MetadataMap } from '@/features/metadata/types';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { primaryKeyOf, suggestTableKey } from '../lib/definition';
import { useModelStore } from '../model-store';

interface TablePickerProps {
  schemaTables: SchemaTable[] | undefined;
  loading: boolean;
  error: boolean;
  /*
   * The connection's table metadata, fetched ONCE by the page above (see
   * DatasetBuilderPage) and handed down rather than fetched here, so this
   * picker stays a pure presentation component.
   *
   * It is ADVISORY: hidden tables and columns are removed from what the picker
   * OFFERS and display names replace physical ones on screen. The definition
   * this builder writes still addresses every column by its real name, and a
   * model that was already saved keeps every field it has.
   */
  metadata?: Pick<MetadataMap, 'tables' | 'columns'>;
}

export function TablePicker({ schemaTables, loading, error, metadata }: TablePickerProps) {
  const { t } = useTranslation('models');
  const definition = useModelStore((state) => state.definition);
  const addTable = useModelStore((state) => state.addTable);
  const removeTable = useModelStore((state) => state.removeTable);
  const renameAlias = useModelStore((state) => state.renameAlias);
  const setTableKey = useModelStore((state) => state.setTableKey);
  const endCoalesce = useModelStore((state) => state.endCoalesce);
  const [search, setSearch] = useState('');

  const filtered = useMemo(() => {
    const list = visibleTables(metadata, schemaTables ?? []);
    const needle = search.trim().toLowerCase();
    return needle === ''
      ? list
      : list.filter(
          (table) =>
            table.name.toLowerCase().includes(needle) ||
            tableLabel(metadata, table.name).toLowerCase().includes(needle),
        );
  }, [metadata, schemaTables, search]);

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-medium text-foreground">{t('tables.available')}</h2>
        <Input
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={t('tables.searchPlaceholder')}
          aria-label={t('tables.searchPlaceholder')}
        />
        {loading && (
          <div className="flex flex-col gap-2" aria-hidden>
            <Skeleton className="h-11" />
            <Skeleton className="h-11" />
            <Skeleton className="h-11" />
          </div>
        )}
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {t('tables.schemaError')}
          </p>
        )}
        {!loading && !error && (
          <ul className="flex flex-col gap-1">
            {filtered.map((table) => (
              <li
                key={table.name}
                className="flex items-center justify-between gap-2 rounded-md border border-border px-3 py-2"
              >
                <div className="flex min-w-0 items-center gap-2">
                  <Table2 aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
                  <div className="min-w-0">
                    <p className="truncate text-sm text-foreground" title={table.name}>
                      {tableLabel(metadata, table.name)}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {t('tables.columns', {
                        count: visibleColumns(metadata, table.name, table.columns).length,
                      })}
                    </p>
                  </div>
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('tables.add', { name: table.name })}
                  onClick={() => {
                    // Hidden columns are not offered, and a curated column name
                    // becomes the field's starting label.
                    addTable({
                      name: table.name,
                      columns: visibleColumns(metadata, table.name, table.columns).map(
                        (column) => ({
                          name: column.name,
                          type: column.type,
                          readAs: column.readAs,
                          label: columnDisplayName(metadata, table.name, column.name),
                        }),
                      ),
                    });
                    // Prefill the fan-out key from introspection; the picker
                    // below shows it and lets the user change or clear it.
                    const alias = useModelStore.getState().selectedTableAlias;
                    const key = primaryKeyOf(table);
                    if (alias !== null && key.length > 0) setTableKey(alias, key);
                  }}
                >
                  <Plus aria-hidden className="h-4 w-4" />
                </Button>
              </li>
            ))}
            {filtered.length === 0 && (
              <li className="py-2 text-sm text-muted-foreground">{t('tables.noResults')}</li>
            )}
          </ul>
        )}
      </section>

      <section className="flex flex-col gap-3">
        <h2 className="text-sm font-medium text-foreground">{t('tables.chosen')}</h2>
        {definition.tables.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('tables.empty')}</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {definition.tables.map((table, index) => (
              <li
                key={`${table.name}:${index}`}
                className="flex items-center gap-3 rounded-md border border-border px-3 py-2"
              >
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-xs text-muted-foreground">{table.name}</span>
                    {definition.primary === table.alias && (
                      <Badge variant="secondary">{t('tables.primary')}</Badge>
                    )}
                  </div>
                  <Input
                    value={table.alias}
                    aria-label={t('tables.aliasLabel', { name: table.name })}
                    onChange={(event) => renameAlias(table.alias, event.target.value)}
                    onBlur={endCoalesce}
                    className="h-8 font-mono text-xs"
                  />
                  <TableKeyPicker
                    alias={table.alias}
                    tableName={table.name}
                    value={table.key ?? []}
                    columns={
                      schemaTables?.find((entry) => entry.name === table.name)?.columns ?? []
                    }
                    suggestion={suggestTableKey(table.name, schemaTables)}
                    onChange={(key) => setTableKey(table.alias, key)}
                  />
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={t('tables.remove', { alias: table.alias })}
                  onClick={() => removeTable(table.alias)}
                >
                  <Trash2 aria-hidden className="h-4 w-4" />
                </Button>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

interface TableKeyPickerProps {
  alias: string;
  tableName: string;
  value: readonly string[];
  columns: ReadonlyArray<{ name: string }>;
  suggestion: readonly string[];
  onChange: (key: string[]) => void;
}

/**
 * Multi-column key picker: every column of the table is a toggle, the
 * introspected primary key is offered as a one-click default, and clearing
 * every column removes the key entirely (the wire never carries an empty
 * list).
 */
function TableKeyPicker({
  alias,
  tableName,
  value,
  columns,
  suggestion,
  onChange,
}: TableKeyPickerProps) {
  const { t } = useTranslation('models');
  const selected = new Set(value);
  const matchesSuggestion =
    suggestion.length > 0 &&
    suggestion.length === value.length &&
    suggestion.every((column) => selected.has(column));

  return (
    <div className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
          <KeyRound aria-hidden className="h-3 w-3" />
          {t('tables.key')}
        </span>
        {columns.length === 0 ? (
          <span className="text-xs text-muted-foreground">{t('tables.keyNoColumns')}</span>
        ) : (
          columns.map((column) => {
            const active = selected.has(column.name);
            return (
              <button
                key={column.name}
                type="button"
                aria-pressed={active}
                aria-label={t('tables.keyToggle', { column: column.name, alias })}
                onClick={() =>
                  onChange(
                    active
                      ? value.filter((entry) => entry !== column.name)
                      : [...value, column.name],
                  )
                }
                className={[
                  'rounded-full border px-2 py-0.5 font-mono text-[11px] transition-colors',
                  active
                    ? 'border-primary bg-primary/10 text-foreground'
                    : 'border-border text-muted-foreground hover:bg-accent hover:text-accent-foreground',
                ].join(' ')}
              >
                {column.name}
              </button>
            );
          })
        )}
        {suggestion.length > 0 && !matchesSuggestion && (
          <Button
            variant="ghost"
            size="sm"
            className="h-6 px-2 text-xs"
            onClick={() => onChange([...suggestion])}
          >
            {t('tables.keySuggested', { columns: suggestion.join(', ') })}
          </Button>
        )}
      </div>
      <p className="text-[11px] text-muted-foreground">
        {value.length === 0
          ? t('tables.keyEmptyHint', { name: tableName })
          : t('tables.keyHint', { name: tableName })}
      </p>
    </div>
  );
}
