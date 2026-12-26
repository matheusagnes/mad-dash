import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  COLUMN_TYPES,
  problem,
  useExplore,
  type Column,
  type Preview,
  type Sample,
  type TableOptions,
} from './api';
import { selectClass } from './Fields';

/** What is typed about where the rows are, as text. */
interface Where {
  base: string;
  spreadsheet: string;
  sheet: string;
  header: string;
  path: string;
  records: string;
  query: string;
  paging: string;
  param: string;
  next: string;
  sinceParam: string;
}

const PAGING = ['none', 'page', 'offset', 'cursor', 'link'] as const;

function whereOf(options: Partial<TableOptions> | null): Where {
  const text = (value: unknown) => (typeof value === 'string' ? value : '');
  const paging = (options?.paging ?? {}) as Record<string, unknown>;
  const query = Array.isArray(options?.query)
    ? (options.query as { name: string; value: string }[])
    : [];
  return {
    base: text(options?.base),
    spreadsheet: text(options?.spreadsheet),
    sheet: text(options?.sheet),
    header: text(options?.header) || '1',
    path: text(options?.path),
    records: text(options?.records),
    query: query.map(({ name, value }) => `${name}=${value}`).join('\n'),
    paging: text(paging.kind) || 'none',
    param: text(paging.param),
    next: text(paging.next),
    sinceParam: text(options?.sinceParam),
  };
}

function optionsOf(connector: string, where: Where): Record<string, unknown> {
  if (connector === 'google_sheets') {
    return { spreadsheet: where.spreadsheet.trim(), sheet: where.sheet, header: where.header };
  }
  if (connector === 'airtable') return { base: where.base.trim(), sheet: where.sheet };
  if (connector === 'file') return { sheet: where.sheet };
  return {
    path: where.path.trim(),
    records: where.records.trim(),
    query: where.query
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => {
        const [name = '', ...value] = line.split('=');
        return { name: name.trim(), value: value.join('=').trim() };
      }),
    paging: { kind: where.paging, param: where.param.trim(), next: where.next.trim() },
    ...(where.sinceParam.trim() === '' ? {} : { sinceParam: where.sinceParam.trim() }),
  };
}

/** A name for a table, as the server takes it. */
export const tableName = (text: string) =>
  text
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^[^a-z]+|_+$/g, '')
    .slice(0, 40);

/** Where the rows are, and what each column is. Nothing is saved here. */
export function TableChooser({
  connector,
  connection,
  options,
  samples = [],
  saving,
  submit,
  onSubmit,
}: {
  connector: string;
  connection: string;
  /** What was chosen before. Its table keeps the name. */
  options: Partial<TableOptions> | null;
  /** Lists of the service that are already described. */
  samples?: Sample[];
  saving: boolean;
  submit: string;
  onSubmit: (options: TableOptions, name: string) => void;
}) {
  const { t } = useTranslation('connectors');
  const id = useId();
  const explore = useExplore();
  const [where, setWhere] = useState(() => whereOf(options));
  const [name, setName] = useState(options?.table ?? '');
  const [preview, setPreview] = useState<Preview | null>(null);
  const [rows, setRows] = useState<Column[]>([]);
  const [taken, setTaken] = useState<string[]>([]);
  const [keys, setKeys] = useState<string[]>([]);

  const change = (part: Partial<Where>) => {
    setWhere({ ...where, ...part });
    setPreview(null);
  };

  const look = (at: Where) =>
    explore.mutate(
      { connection, options: optionsOf(connector, at) },
      {
        onSuccess: (found) => {
          setPreview(found);
          const before = options?.columns ?? [];
          setRows(
            found.columns.map((column) => ({
              ...column,
              ...before.find((one) => one.from === column.from),
            })),
          );
          // What is personal waits for somebody to choose it.
          setTaken(
            before.length > 0
              ? before.map((column) => column.from)
              : found.columns.filter((column) => !column.personal).map((column) => column.from),
          );
          setKeys(options?.key ?? found.key);
        },
      },
    );

  const text = (field: keyof Where, more: { required?: boolean; type?: string } = {}) => (
    <div className="flex flex-col gap-2">
      <Label htmlFor={`${id}-${field}`}>{t(`where.${field}`)}</Label>
      <Input
        id={`${id}-${field}`}
        value={where[field]}
        aria-describedby={`${id}-${field}-hint`}
        onChange={(event) => change({ [field]: event.target.value })}
        {...more}
      />
      <p id={`${id}-${field}-hint`} className="text-xs text-muted-foreground">
        {t(`whereHints.${field}`)}
      </p>
    </div>
  );

  const places = preview?.places ?? [];
  const isSheet = ['google_sheets', 'airtable', 'file'].includes(connector);
  const chosen = rows.filter((row) => taken.includes(row.from));
  const update = (from: string, part: Partial<Column>) =>
    setRows(rows.map((row) => (row.from === from ? { ...row, ...part } : row)));

  return (
    <div className="flex flex-col gap-6">
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault();
          look(where);
        }}
      >
        {connector === 'google_sheets' && (
          <div className="grid gap-4 sm:grid-cols-[1fr_8rem]">
            {text('spreadsheet', { required: true })}
            {text('header', { type: 'number' })}
          </div>
        )}
        {connector === 'airtable' && text('base', { required: true })}
        {options === null && samples.length > 0 && (
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-sample`}>{t('sample')}</Label>
            <select
              id={`${id}-sample`}
              className={selectClass}
              defaultValue=""
              onChange={(event) => {
                const sample = samples.find((one) => one.name === event.target.value);
                setWhere(whereOf(sample?.options ?? null));
                setName(sample?.title ?? '');
                setPreview(null);
              }}
            >
              <option value="">{t('otherTable')}</option>
              {samples.map((sample) => (
                <option key={sample.name} value={sample.name}>
                  {sample.title}
                </option>
              ))}
            </select>
          </div>
        )}
        {!isSheet && (
          <>
            <div className="grid gap-4 sm:grid-cols-2">
              {text('path')}
              {text('records')}
            </div>
            <details className="rounded-md border p-3">
              <summary className="cursor-pointer text-sm font-medium">{t('more')}</summary>
              <div className="mt-4 flex flex-col gap-4">
                <div className="flex flex-col gap-2">
                  <Label htmlFor={`${id}-query`}>{t('where.query')}</Label>
                  <textarea
                    id={`${id}-query`}
                    rows={3}
                    className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs"
                    value={where.query}
                    aria-describedby={`${id}-query-hint`}
                    onChange={(event) => change({ query: event.target.value })}
                  />
                  <p id={`${id}-query-hint`} className="text-xs text-muted-foreground">
                    {t('whereHints.query')}
                  </p>
                </div>
                <div className="flex flex-col gap-2">
                  <Label htmlFor={`${id}-paging`}>{t('where.paging')}</Label>
                  <select
                    id={`${id}-paging`}
                    className={selectClass}
                    value={where.paging}
                    onChange={(event) => change({ paging: event.target.value })}
                  >
                    {PAGING.map((one) => (
                      <option key={one} value={one}>
                        {t(`paging.${one}`)}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="grid gap-4 sm:grid-cols-2">
                  {['page', 'offset', 'cursor'].includes(where.paging) &&
                    text('param', { required: true })}
                  {where.paging === 'cursor' && text('next', { required: true })}
                  {where.paging === 'link' && text('next')}
                </div>
                {text('sinceParam')}
              </div>
            </details>
          </>
        )}
        <div>
          <Button type="submit" variant="outline" disabled={explore.isPending}>
            {t(explore.isPending ? 'looking' : 'look')}
          </Button>
        </div>
        {explore.isError && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {problem(explore.error, t)}
          </p>
        )}
      </form>

      {places.length > (isSheet ? 1 : 0) && (
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-place`}>
            {t(connector === 'airtable' ? 'where.table' : isSheet ? 'where.sheet' : 'foundLists')}
          </Label>
          <select
            id={`${id}-place`}
            className={selectClass}
            value={isSheet ? where.sheet || places[0] : ''}
            disabled={explore.isPending}
            onChange={(event) => {
              const next = { ...where, [isSheet ? 'sheet' : 'records']: event.target.value };
              setWhere(next);
              look(next);
            }}
          >
            {!isSheet && <option value="">{t('chooseList')}</option>}
            {places.map((place) => (
              <option key={place} value={place}>
                {place}
              </option>
            ))}
          </select>
        </div>
      )}

      {preview !== null && rows.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('nothingThere')}
        </p>
      )}

      {preview !== null && rows.length > 0 && (
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            const names = chosen.map((row) => row.name);
            onSubmit(
              {
                ...optionsOf(connector, where),
                table: options?.table ?? tableName(name),
                columns: chosen,
                key: keys.filter((one) => names.includes(one)),
                known: [
                  ...new Set(rows.map((row) => (isSheet ? row.from : row.from.split('.')[0]))),
                ],
              },
              name.trim(),
            );
          }}
        >
          {options === null && (
            <div className="flex flex-col gap-2">
              <Label htmlFor={`${id}-name`}>{t('tableName')}</Label>
              <Input
                id={`${id}-name`}
                required
                maxLength={80}
                value={name}
                aria-describedby={`${id}-name-hint`}
                onChange={(event) => setName(event.target.value)}
              />
              <p id={`${id}-name-hint`} className="text-xs text-muted-foreground">
                {tableName(name) === ''
                  ? t('tableNameHint')
                  : t('tableNameAs', { name: tableName(name) })}
              </p>
            </div>
          )}
          <div
            className="overflow-x-auto rounded-lg border"
            tabIndex={0}
            role="region"
            aria-label={t('columns')}
          >
            <table className="w-full min-w-[40rem] text-sm">
              <thead className="bg-muted/50 text-left text-xs text-muted-foreground">
                <tr>
                  {['read', 'title', 'type', 'example', 'identifies'].map((head) => (
                    <th key={head} scope="col" className="px-3 py-2 font-medium">
                      {t(`columnHead.${head}`)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {rows.map((row, at) => (
                  <tr key={row.from}>
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        className="h-4 w-4 accent-primary"
                        aria-label={t('readColumn', { name: row.from })}
                        checked={taken.includes(row.from)}
                        onChange={(event) =>
                          setTaken(
                            event.target.checked
                              ? [...taken, row.from]
                              : taken.filter((one) => one !== row.from),
                          )
                        }
                      />
                    </td>
                    <td className="px-3 py-2">
                      <span className="flex items-center gap-2">
                        <Input
                          className="h-8 min-w-32"
                          aria-label={t('titleOf', { name: row.from })}
                          value={row.label}
                          onChange={(event) => update(row.from, { label: event.target.value })}
                        />
                        {row.personal && <Badge variant="outline">{t('personal')}</Badge>}
                      </span>
                    </td>
                    <td className="px-3 py-2">
                      <select
                        className={`${selectClass} h-8 min-w-28`}
                        aria-label={t('typeOf', { name: row.from })}
                        value={row.type}
                        onChange={(event) =>
                          update(row.from, { type: event.target.value as Column['type'] })
                        }
                      >
                        {COLUMN_TYPES.map((type) => (
                          <option key={type} value={type}>
                            {t(`types.${type}`)}
                          </option>
                        ))}
                      </select>
                    </td>
                    <td className="max-w-48 truncate px-3 py-2 text-muted-foreground">
                      {preview.rows.map((cells) => cells[at]).find((cell) => cell) ?? '—'}
                    </td>
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        className="h-4 w-4 accent-primary"
                        aria-label={t('identifiesRow', { name: row.from })}
                        disabled={!taken.includes(row.from)}
                        checked={taken.includes(row.from) && keys.includes(row.name)}
                        onChange={(event) =>
                          setKeys(
                            event.target.checked
                              ? [...keys, row.name]
                              : keys.filter((one) => one !== row.name),
                          )
                        }
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="text-xs text-muted-foreground">
            {t(where.sinceParam.trim() === '' || isSheet ? 'wholeHint' : 'changedHint')}
          </p>
          <div>
            <Button
              type="submit"
              disabled={
                saving ||
                chosen.length === 0 ||
                (options === null && tableName(name) === '') ||
                (!isSheet &&
                  where.sinceParam.trim() !== '' &&
                  !chosen.some((row) => keys.includes(row.name)))
              }
            >
              {submit}
            </Button>
          </div>
        </form>
      )}
    </div>
  );
}
