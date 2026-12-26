/**
 * The right pane of Settings › Metadados: everything an admin can say about
 * ONE table.
 *
 * Shape of the interaction, and why:
 *
 *  - a LOCAL DRAFT, one "Salvar" button. Column work is bulk work ("hide every
 *    `*_id`", "these six are currency"), and a save-per-keystroke would turn one
 *    decision into forty requests — and forty chances to leave the schema half
 *    curated. The draft is compared against the loaded baseline, so the request
 *    carries only what actually changed;
 *  - BULK ACTIONS operate on the same draft, which is what makes them
 *    reviewable before they land;
 *  - a LIVE PREVIEW of the effect, rendered from the draft, so "what will people
 *    see?" is answered before saving rather than by going to /browse afterwards;
 *  - "restaurar padrão" per column clears every override of that column. Saving
 *    then deletes the stored row entirely — a real reset, not an override that
 *    happens to match the default.
 */
import { ChevronRight, Loader2, RotateCcw, Save } from 'lucide-react';
import { Fragment, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ReadingOptions, readAsOf } from '@/features/datasets/components/ReadingControls';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { errorText } from '@/lib/error-text';
import { cn } from '@/lib/cn';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { OwnerMenu } from '@/features/history/SavedContentMenu';
import type { Owner } from '@/features/history/types';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useMetadataColumns, useUpdateMetadata } from '../queries';
import {
  CURRENCIES,
  type ColumnPatch,
  type Currency,
  type MetadataColumnRow,
  type SemanticType,
  type TableKind,
  type TablePatch,
  TABLE_KINDS,
} from '../types';

/** Columns whose name ends in `_id` / is `id` — the classic "hide these" set. */
const ID_COLUMN = /(^id$|_id$|_fk$|^uuid$|_uuid$)/i;

interface ColumnDraft {
  displayName: string;
  description: string;
  hidden: boolean;
  semanticType: SemanticType | '';
  currency: Currency | '';
  decimals: string;
  compact: boolean;
  /** `type|read`, or nothing for the type of the column. */
  readAs: string;
  fkTable: string;
  fkKeyColumn: string;
  fkLabelColumn: string;
}

interface TableDraft {
  displayName: string;
  description: string;
  hidden: boolean;
  labelColumn: string;
  internal: boolean;
  library: boolean;
  kind: TableKind | '';
  owner: Owner | null;
}

const EMPTY_COLUMN_DRAFT: ColumnDraft = {
  displayName: '',
  description: '',
  hidden: false,
  semanticType: '',
  currency: '',
  decimals: '',
  compact: false,
  readAs: '',
  fkTable: '',
  fkKeyColumn: '',
  fkLabelColumn: '',
};

function columnDraftOf(row: MetadataColumnRow): ColumnDraft {
  return {
    displayName: row.displayName ?? '',
    description: row.description ?? '',
    hidden: row.hidden,
    semanticType: row.semanticType ?? '',
    currency: row.formatOptions?.currency ?? '',
    decimals: row.formatOptions?.decimals === undefined ? '' : String(row.formatOptions.decimals),
    compact: row.formatOptions?.compact ?? false,
    readAs: row.readAs ? `${row.readAs.type}|${row.readAs.read}` : '',
    fkTable: row.fk?.table ?? '',
    fkKeyColumn: row.fk?.keyColumn ?? '',
    fkLabelColumn: row.fk?.labelColumn ?? '',
  };
}

/** The choice of not reading a text as what its values were found to be. */
const AS_TEXT = 'string|';

const isReadAsAnother = (row: MetadataColumnRow, draft: ColumnDraft) =>
  draft.readAs === '' ? row.found !== undefined : draft.readAs !== AS_TEXT;

const same = (a: ColumnDraft, b: ColumnDraft) => JSON.stringify(a) === JSON.stringify(b);

/**
 * Draft → wire patch. `formatOptions` are only ever sent under a numeric
 * intent, and an intent-less column sends explicit nulls — the backend refuses
 * options without an intent, exactly like a dataset field would.
 */
function columnPatch(column: string, draft: ColumnDraft): ColumnPatch {
  const numeric =
    draft.semanticType === 'currency' ||
    draft.semanticType === 'percent' ||
    draft.semanticType === 'quantity';

  const formatOptions: Record<string, unknown> = {};
  if (draft.semanticType === 'currency' && draft.currency !== '') {
    formatOptions.currency = draft.currency;
  }
  if (numeric && draft.decimals !== '' && Number.isInteger(Number(draft.decimals))) {
    formatOptions.decimals = Number(draft.decimals);
  }
  if (numeric && draft.compact) formatOptions.compact = true;

  return {
    column,
    displayName: draft.displayName.trim() === '' ? null : draft.displayName.trim(),
    description: draft.description.trim() === '' ? null : draft.description.trim(),
    hidden: draft.hidden,
    semanticType: draft.semanticType === '' ? null : draft.semanticType,
    formatOptions: Object.keys(formatOptions).length > 0 ? formatOptions : null,
    readAs: readAsOf(draft.readAs),
    fk:
      draft.fkTable !== '' && draft.fkKeyColumn !== ''
        ? {
            table: draft.fkTable,
            keyColumn: draft.fkKeyColumn,
            labelColumn: draft.fkLabelColumn === '' ? null : draft.fkLabelColumn,
          }
        : null,
  };
}

export function TableMetadataEditor({ ulid, table }: { ulid: string; table: string }) {
  const { t } = useTranslation('metadata');
  const query = useMetadataColumns(ulid, table);
  const update = useUpdateMetadata(ulid);

  const [baseline, setBaseline] = useState<{
    table: TableDraft;
    columns: Record<string, ColumnDraft>;
  } | null>(null);
  const [tableDraft, setTableDraft] = useState<TableDraft | null>(null);
  const [columnDrafts, setColumnDrafts] = useState<Record<string, ColumnDraft>>({});
  const [selection, setSelection] = useState<string[]>([]);
  const [expanded, setExpanded] = useState<string | null>(null);
  const [bulkSemanticType, setBulkSemanticType] = useState<SemanticType | ''>('');

  const rows = useMemo(() => query.data?.columns ?? [], [query.data]);

  // The baseline is captured ONCE per (connection, table) — the component is
  // remounted by its key when either changes. A background refetch therefore
  // cannot overwrite an edit in progress.
  if (query.data && baseline === null) {
    const columns: Record<string, ColumnDraft> = {};
    for (const row of query.data.columns) columns[row.name] = columnDraftOf(row);

    const next: TableDraft = {
      displayName: query.data.table.displayName ?? '',
      description: query.data.table.description ?? '',
      hidden: query.data.table.hidden,
      labelColumn: query.data.table.labelColumn ?? '',
      internal: query.data.table.internal,
      library: query.data.table.library,
      kind: query.data.table.kind ?? '',
      owner: query.data.table.owner,
    };

    setBaseline({ table: next, columns });
    setTableDraft(next);
    setColumnDrafts(columns);
  }

  if (query.isPending || tableDraft === null || baseline === null) {
    return <Skeleton className="h-72 w-full" data-testid="metadata-columns-loading" />;
  }

  if (query.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('tables.loadError')}
      </p>
    );
  }

  const patch = (column: string, changes: Partial<ColumnDraft>) =>
    setColumnDrafts((current) => ({
      ...current,
      [column]: { ...(current[column] ?? EMPTY_COLUMN_DRAFT), ...changes },
    }));

  const patchMany = (columns: readonly string[], changes: Partial<ColumnDraft>) =>
    setColumnDrafts((current) => {
      const next = { ...current };
      for (const column of columns) {
        next[column] = { ...(next[column] ?? EMPTY_COLUMN_DRAFT), ...changes };
      }
      return next;
    });

  const changedColumns = rows
    .filter(
      (row) =>
        !same(
          columnDrafts[row.name] ?? EMPTY_COLUMN_DRAFT,
          baseline.columns[row.name] ?? EMPTY_COLUMN_DRAFT,
        ),
    )
    .map((row) => row.name);

  const tableChanged = JSON.stringify(tableDraft) !== JSON.stringify(baseline.table);
  const dirty = tableChanged || changedColumns.length > 0;

  const save = () => {
    const attributes: TablePatch = {
      displayName: tableDraft.displayName.trim() === '' ? null : tableDraft.displayName.trim(),
      description: tableDraft.description.trim() === '' ? null : tableDraft.description.trim(),
      hidden: tableDraft.hidden,
      labelColumn: tableDraft.labelColumn === '' ? null : tableDraft.labelColumn,
      internal: tableDraft.internal,
      library: tableDraft.library,
      kind: tableDraft.kind === '' ? null : tableDraft.kind,
      ownerUlid: tableDraft.owner?.ulid ?? null,
    };

    update.mutate(
      {
        table,
        ...(tableChanged ? { attributes } : {}),
        columns: changedColumns.map((column) =>
          columnPatch(column, columnDrafts[column] ?? EMPTY_COLUMN_DRAFT),
        ),
      },
      {
        onSuccess: () => {
          setBaseline({ table: tableDraft, columns: columnDrafts });
          setSelection([]);
          toast.success(t('saved'));
        },
        onError: (error) => toast.error(errorText(error, t('saveError'))),
      },
    );
  };

  const idColumns = rows.filter((row) => ID_COLUMN.test(row.name)).map((row) => row.name);
  const allSelected = selection.length > 0 && selection.length === rows.length;

  return (
    <div className="flex min-w-0 flex-col gap-4">
      {/* ---- table level ------------------------------------------------ */}
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="flex flex-col gap-1">
          <span className="text-xs font-medium text-foreground">{t('table.displayName')}</span>
          <Input
            value={tableDraft.displayName}
            placeholder={table}
            aria-label={t('table.displayName')}
            onChange={(event) => setTableDraft({ ...tableDraft, displayName: event.target.value })}
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-medium text-foreground">{t('table.labelColumn')}</span>
          <NativeSelect
            value={tableDraft.labelColumn}
            aria-label={t('table.labelColumn')}
            onChange={(event) => setTableDraft({ ...tableDraft, labelColumn: event.target.value })}
          >
            <option value="">{t('table.labelColumnNone')}</option>
            {rows.map((row) => (
              <option key={row.name} value={row.name}>
                {row.name}
              </option>
            ))}
          </NativeSelect>
          <span className="text-[11px] text-muted-foreground">{t('table.labelColumnHint')}</span>
        </label>

        <label className="flex flex-col gap-1 sm:col-span-2">
          <span className="text-xs font-medium text-foreground">{t('table.description')}</span>
          <Input
            value={tableDraft.description}
            aria-label={t('table.description')}
            onChange={(event) => setTableDraft({ ...tableDraft, description: event.target.value })}
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-xs font-medium text-foreground">{t('table.kind')}</span>
          <NativeSelect
            value={tableDraft.kind}
            aria-label={t('table.kind')}
            onChange={(event) =>
              setTableDraft({ ...tableDraft, kind: event.target.value as TableKind | '' })
            }
          >
            <option value="">{t('table.kindNone')}</option>
            {TABLE_KINDS.map((kind) => (
              <option key={kind} value={kind}>
                {t(`kinds.${kind}`)}
              </option>
            ))}
          </NativeSelect>
        </label>

        <div className="flex flex-col items-start gap-1">
          <span className="text-xs font-medium text-foreground">{t('table.owner')}</span>
          <OwnerMenu
            owner={tableDraft.owner}
            onChange={(_, owner) => setTableDraft({ ...tableDraft, owner })}
          />
        </div>

        {(['library', 'internal'] as const).map((name) => (
          <label key={name} className="flex flex-wrap items-center gap-2 sm:col-span-2">
            <Checkbox
              checked={tableDraft[name]}
              aria-label={t(`table.${name}`)}
              onCheckedChange={(checked) =>
                setTableDraft({ ...tableDraft, [name]: checked === true })
              }
            />
            <span className="text-sm text-foreground">{t(`table.${name}`)}</span>
            <span className="text-xs text-muted-foreground">{t(`table.${name}Hint`)}</span>
          </label>
        ))}

        <label className="flex items-center gap-2 sm:col-span-2">
          <Checkbox
            checked={tableDraft.hidden}
            aria-label={t('table.hidden')}
            onCheckedChange={(checked) =>
              setTableDraft({ ...tableDraft, hidden: checked === true })
            }
          />
          <span className="text-sm text-foreground">{t('table.hidden')}</span>
          <span className="text-xs text-muted-foreground">{t('table.hiddenHint')}</span>
        </label>
      </div>

      {/* ---- bulk actions ------------------------------------------------ */}
      <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-secondary/30 px-3 py-2">
        <span className="text-xs font-medium text-foreground">{t('bulk.title')}</span>
        <span className="text-xs text-muted-foreground">
          {t('bulk.selected', { count: selection.length })}
        </span>
        <span className="flex-1" />

        <Button
          size="sm"
          variant="outline"
          disabled={idColumns.length === 0}
          onClick={() => {
            patchMany(idColumns, { hidden: true });
            toast.success(t('bulk.hidIdColumns', { count: idColumns.length }));
          }}
        >
          {t('bulk.hideIdColumns')}
        </Button>

        <Button
          size="sm"
          variant="outline"
          disabled={selection.length === 0}
          onClick={() => patchMany(selection, { hidden: true })}
        >
          {t('bulk.hideSelected')}
        </Button>

        <Button
          size="sm"
          variant="outline"
          disabled={selection.length === 0}
          onClick={() => patchMany(selection, { hidden: false })}
        >
          {t('bulk.showSelected')}
        </Button>

        <NativeSelect
          value={bulkSemanticType}
          aria-label={t('bulk.semanticType')}
          className="h-8"
          onChange={(event) => setBulkSemanticType(event.target.value as SemanticType | '')}
        >
          <option value="">{t('columns.semanticTypeNone')}</option>
          {(
            ['currency', 'percent', 'quantity', 'country', 'url', 'email', 'identifier'] as const
          ).map((option) => (
            <option key={option} value={option}>
              {t(`semanticTypes.${option}`)}
            </option>
          ))}
        </NativeSelect>

        <Button
          size="sm"
          variant="outline"
          disabled={selection.length === 0 || bulkSemanticType === ''}
          onClick={() => {
            // A semantic type only pairs with a matching storage type — the
            // server's own list. Columns that cannot take it are skipped
            // rather than making the whole bulk action a 422.
            const eligible = rows
              .filter(
                (row) =>
                  selection.includes(row.name) &&
                  row.semanticTypeOptions.includes(bulkSemanticType as SemanticType),
              )
              .map((row) => row.name);

            patchMany(eligible, {
              semanticType: bulkSemanticType,
              ...(bulkSemanticType === 'currency' ? { currency: CURRENCIES[0] } : {}),
            });

            toast.success(
              t('bulk.applied', {
                count: eligible.length,
                skipped: selection.length - eligible.length,
              }),
            );
          }}
        >
          {t('bulk.apply')}
        </Button>
      </div>

      {/* ---- columns ------------------------------------------------------ */}
      <div className="overflow-x-auto rounded-lg border border-border">
        <table className="w-full text-left text-xs">
          <thead className="bg-secondary/50 text-muted-foreground">
            <tr>
              <th scope="col" className="w-8 px-2 py-1.5">
                <Checkbox
                  checked={allSelected}
                  aria-label={t('columns.selectAll')}
                  onCheckedChange={(checked) =>
                    setSelection(checked === true ? rows.map((row) => row.name) : [])
                  }
                />
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('columns.physical')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('columns.display')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('columns.hidden')}
              </th>
              <th scope="col" className="px-2 py-1.5 font-medium">
                {t('columns.semanticType')}
              </th>
              <th scope="col" className="w-20 px-2 py-1.5" />
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => {
              const draft = columnDrafts[row.name] ?? EMPTY_COLUMN_DRAFT;
              const open = expanded === row.name;

              return (
                <Fragment key={row.name}>
                  <tr className="border-t border-border align-middle">
                    <td className="px-2 py-1.5">
                      <Checkbox
                        checked={selection.includes(row.name)}
                        aria-label={t('columns.select', { column: row.name })}
                        onCheckedChange={(checked) =>
                          setSelection((current) =>
                            checked === true
                              ? [...current, row.name]
                              : current.filter((name) => name !== row.name),
                          )
                        }
                      />
                    </td>
                    <td className="px-2 py-1.5">
                      <span className="block font-mono text-foreground">{row.name}</span>
                      <span className="text-[11px] text-muted-foreground">
                        {row.nativeType || row.type}
                        {row.isPrimary && ` · ${t('columns.primary')}`}
                        {row.isForeign && ` · ${t('columns.foreign')}`}
                      </span>
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        value={draft.displayName}
                        placeholder={row.name}
                        aria-label={t('columns.displayNameFor', { column: row.name })}
                        className="h-8"
                        onChange={(event) => patch(row.name, { displayName: event.target.value })}
                      />
                    </td>
                    <td className="px-2 py-1.5">
                      <Checkbox
                        checked={draft.hidden}
                        aria-label={t('columns.hideColumn', { column: row.name })}
                        onCheckedChange={(checked) => patch(row.name, { hidden: checked === true })}
                      />
                    </td>
                    <td className="px-2 py-1.5">
                      <div className="flex items-center gap-1">
                        <NativeSelect
                          value={draft.semanticType}
                          disabled={
                            row.semanticTypeOptions.length === 0 || isReadAsAnother(row, draft)
                          }
                          aria-label={t('columns.semanticTypeFor', { column: row.name })}
                          className="h-8"
                          onChange={(event) => {
                            const value = event.target.value as SemanticType | '';
                            patch(row.name, {
                              semanticType: value,
                              currency: value === 'currency' ? draft.currency || CURRENCIES[0] : '',
                            });
                          }}
                        >
                          <option value="">{t('columns.semanticTypeNone')}</option>
                          {row.semanticTypeOptions.map((option) => (
                            <option key={option} value={option}>
                              {t(`semanticTypes.${option}`)}
                            </option>
                          ))}
                        </NativeSelect>

                        {draft.semanticType === 'currency' && (
                          <NativeSelect
                            value={draft.currency}
                            aria-label={t('columns.currencyFor', { column: row.name })}
                            className="h-8"
                            onChange={(event) =>
                              patch(row.name, { currency: event.target.value as Currency })
                            }
                          >
                            {CURRENCIES.map((code) => (
                              <option key={code} value={code}>
                                {code}
                              </option>
                            ))}
                          </NativeSelect>
                        )}
                      </div>
                    </td>
                    <td className="px-2 py-1.5">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          type="button"
                          aria-expanded={open}
                          aria-label={t('columns.more', { column: row.name })}
                          onClick={() => setExpanded(open ? null : row.name)}
                          className="grid h-7 w-7 place-items-center rounded text-muted-foreground hover:text-foreground"
                        >
                          <ChevronRight
                            aria-hidden
                            className={cn('h-4 w-4 transition-transform', open && 'rotate-90')}
                          />
                        </button>
                        <button
                          type="button"
                          aria-label={t('columns.reset', { column: row.name })}
                          title={t('columns.resetHint')}
                          onClick={() => patch(row.name, EMPTY_COLUMN_DRAFT)}
                          className="grid h-7 w-7 place-items-center rounded text-muted-foreground hover:text-foreground"
                        >
                          <RotateCcw aria-hidden className="h-4 w-4" />
                        </button>
                      </div>
                    </td>
                  </tr>

                  {open && (
                    <tr className="border-t border-border bg-secondary/20">
                      <td colSpan={6} className="px-2 py-2">
                        <div className="grid gap-2 sm:grid-cols-2">
                          <label className="flex flex-col gap-1 sm:col-span-2">
                            <span className="text-[11px] font-medium text-foreground">
                              {t('columns.description')}
                            </span>
                            <Input
                              value={draft.description}
                              className="h-8"
                              aria-label={t('columns.descriptionFor', { column: row.name })}
                              onChange={(event) =>
                                patch(row.name, { description: event.target.value })
                              }
                            />
                          </label>

                          {(row.type === 'string' || row.type === 'number') && (
                            <label className="flex flex-col gap-1 sm:col-span-2">
                              <span className="text-[11px] font-medium text-foreground">
                                {t('columns.readAs')}
                              </span>
                              <NativeSelect
                                value={draft.readAs}
                                className="h-8"
                                aria-label={t('columns.readAsFor', { column: row.name })}
                                onChange={(event) =>
                                  patch(row.name, {
                                    readAs: event.target.value,
                                    // What it means was chosen for the other type.
                                    ...(event.target.value === '' || event.target.value === AS_TEXT
                                      ? {}
                                      : { semanticType: '', currency: '' }),
                                  })
                                }
                              >
                                <option value="">
                                  {row.found
                                    ? t('columns.found', {
                                        type: t(`models:types.${row.found.type}`),
                                      })
                                    : t(`models:types.${row.type}`)}
                                </option>
                                {row.found && (
                                  <option value={AS_TEXT}>{t('models:types.string')}</option>
                                )}
                                <ReadingOptions native={row.type} />
                              </NativeSelect>
                            </label>
                          )}

                          <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-foreground">
                              {t('columns.fkTable')}
                            </span>
                            <Input
                              value={draft.fkTable}
                              className="h-8 font-mono"
                              placeholder={t('columns.fkTablePlaceholder')}
                              aria-label={t('columns.fkTableFor', { column: row.name })}
                              onChange={(event) => patch(row.name, { fkTable: event.target.value })}
                            />
                          </label>

                          <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-foreground">
                              {t('columns.fkKey')}
                            </span>
                            <Input
                              value={draft.fkKeyColumn}
                              className="h-8 font-mono"
                              placeholder="id"
                              aria-label={t('columns.fkKeyFor', { column: row.name })}
                              onChange={(event) =>
                                patch(row.name, { fkKeyColumn: event.target.value })
                              }
                            />
                          </label>

                          <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-foreground">
                              {t('columns.fkLabel')}
                            </span>
                            <Input
                              value={draft.fkLabelColumn}
                              className="h-8 font-mono"
                              placeholder={t('columns.fkLabelPlaceholder')}
                              aria-label={t('columns.fkLabelFor', { column: row.name })}
                              onChange={(event) =>
                                patch(row.name, { fkLabelColumn: event.target.value })
                              }
                            />
                            <span className="text-[11px] text-muted-foreground">
                              {t('columns.fkHint')}
                            </span>
                          </label>
                        </div>
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
      </div>

      {/* ---- live preview -------------------------------------------------- */}
      <section className="flex flex-col gap-1 rounded-lg border border-border p-3">
        <h3 className="text-xs font-semibold text-foreground">{t('preview.title')}</h3>
        <p className="text-[11px] text-muted-foreground">{t('preview.hint')}</p>
        <ul data-testid="metadata-preview" className="mt-1 flex flex-wrap gap-1.5">
          {rows.map((row) => {
            const draft = columnDrafts[row.name] ?? EMPTY_COLUMN_DRAFT;
            const label = draft.displayName.trim() === '' ? row.name : draft.displayName.trim();

            return (
              <li key={row.name}>
                <Badge
                  variant={draft.hidden ? 'outline' : 'secondary'}
                  className={cn('font-normal', draft.hidden && 'line-through opacity-60')}
                >
                  {label}
                  {draft.fkTable !== '' && draft.fkKeyColumn !== '' && (
                    <span className="ml-1 font-mono text-[10px] text-muted-foreground">
                      → {draft.fkTable}
                    </span>
                  )}
                </Badge>
              </li>
            );
          })}
        </ul>
      </section>

      <div className="flex items-center gap-2">
        <Button disabled={!dirty || update.isPending} onClick={save}>
          {update.isPending ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <Save aria-hidden className="h-4 w-4" />
          )}
          {t('save')}
        </Button>
        {dirty && <span className="text-xs text-muted-foreground">{t('dirty')}</span>}
      </div>
    </div>
  );
}
