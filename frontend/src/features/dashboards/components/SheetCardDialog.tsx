/** The small spreadsheet of a dashboard: names of columns, cells and formulas, with the results of
 *  the server next to what is written. */
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { type FormEvent, type KeyboardEvent, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { formatNumber } from '@/shared/blocks/format';
import type { TableBlock } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { dashboardsApi } from '../api';
import { MAX_TEXT_TITLE } from '../lib/layout';
import {
  cellName,
  columnName,
  MAX_CELL,
  MAX_SHEET_COLUMNS,
  MAX_SHEET_ROWS,
  newSheet,
  paste,
  readCell,
  withCell,
  withColumns,
  withRows,
  writeCell,
} from '../lib/sheet';
import type { Sheet, SheetCell, SheetFormat, TextItem } from '../types';

export type SheetFields = Pick<TextItem, 'title' | 'sheet' | 'block'>;

interface Props {
  item?: TextItem;
  onSave: (fields: SheetFields) => void;
  onClose: () => void;
}

const FORMATS: Record<string, SheetFormat | undefined> = {
  plain: undefined,
  number: { kind: 'number', decimals: 2 },
  BRL: { kind: 'currency', currency: 'BRL' },
  USD: { kind: 'currency', currency: 'USD' },
  EUR: { kind: 'currency', currency: 'EUR' },
  percent: { kind: 'percent' },
};

const nameOfFormat = (format?: SheetFormat) =>
  format === undefined
    ? 'plain'
    : format.kind === 'currency'
      ? (format.currency ?? '')
      : format.kind;

const resultsOf = (sheet: Sheet) => ({
  queryKey: ['sheet-results', sheet] as const,
  queryFn: () => dashboardsApi.calculateSheet(sheet),
  staleTime: Infinity,
});

export function SheetCardDialog({ item, onSave, onClose }: Props) {
  const { t, i18n } = useTranslation('dash');
  const id = useId();
  const client = useQueryClient();
  const table = useRef<HTMLTableElement>(null);
  const [title, setTitle] = useState(item?.title ?? '');
  const [sheet, setSheet] = useState(() => item?.sheet ?? newSheet());
  const [asked, setAsked] = useState(sheet);
  const [isSaving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  useEffect(() => {
    const timer = setTimeout(() => setAsked(sheet), 300);
    return () => clearTimeout(timer);
  }, [sheet]);
  const results = useQuery({ ...resultsOf(asked), placeholderData: keepPreviousData });

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSaving(true);
    setProblem(null);
    try {
      onSave({ title: title.trim(), sheet, block: await client.fetchQuery(resultsOf(sheet)) });
      onClose();
    } catch (error) {
      setProblem(errorText(error));
      setSaving(false);
    }
  };

  const focus = (row: number, column: number) =>
    table.current
      ?.querySelector<HTMLInputElement>(`[data-cell="${cellName(row, column)}"]`)
      ?.focus();

  const sizes = [
    ['rows', sheet.rows.length, MAX_SHEET_ROWS, withRows],
    ['columns', sheet.columns.length, MAX_SHEET_COLUMNS, withColumns],
  ] as const;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] max-w-4xl overflow-y-auto">
        <form className="flex min-w-0 flex-col gap-4" onSubmit={(event) => void submit(event)}>
          <DialogHeader>
            <DialogTitle>{t(item ? 'sheet.edit' : 'sheet.new')}</DialogTitle>
            <DialogDescription>{t('sheet.description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>{t('sheet.title')}</Label>
            <Input
              id={`${id}-title`}
              value={title}
              maxLength={MAX_TEXT_TITLE}
              onChange={(event) => setTitle(event.target.value)}
            />
          </div>
          <div className="max-h-[50vh] overflow-auto rounded-md border border-border">
            <table ref={table} className="border-collapse text-sm" aria-label={t('sheet.cells')}>
              <thead>
                <tr>
                  <td className="w-10 border-b border-r border-border bg-muted" />
                  {sheet.columns.map((column, x) => {
                    const name = columnName(x);
                    const change = (more: Partial<typeof column>) =>
                      setSheet({
                        ...sheet,
                        columns: sheet.columns.map((old, at) =>
                          at === x ? { ...old, ...more } : old,
                        ),
                      });
                    const format = nameOfFormat(column.format);
                    return (
                      <th
                        key={name}
                        scope="col"
                        className="min-w-36 border-b border-r border-border bg-muted p-1 font-normal"
                      >
                        <span className="text-xs text-muted-foreground">{name}</span>
                        <input
                          className="block h-8 w-full rounded-sm border border-input bg-background px-2 font-semibold focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                          value={column.label}
                          maxLength={120}
                          placeholder={t('sheet.columnName')}
                          aria-label={t('sheet.nameOf', { name })}
                          onChange={(event) => change({ label: event.target.value })}
                        />
                        <select
                          className="mt-1 block h-8 w-full rounded-sm border border-input bg-background px-1 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                          value={format}
                          aria-label={t('sheet.formatOf', { name })}
                          onChange={(event) => change({ format: FORMATS[event.target.value] })}
                        >
                          {[...new Set([...Object.keys(FORMATS), format])].map((one) => (
                            <option key={one} value={one}>
                              {one in FORMATS && !/^[A-Z]{3}$/.test(one)
                                ? t(`sheet.formats.${one}`)
                                : t('sheet.formats.currency', { code: one })}
                            </option>
                          ))}
                        </select>
                      </th>
                    );
                  })}
                </tr>
              </thead>
              <tbody>
                {sheet.rows.map((cells, y) => (
                  <tr key={y}>
                    <th
                      scope="row"
                      className="border-b border-r border-border bg-muted px-2 text-xs font-normal text-muted-foreground"
                    >
                      {y + 1}
                    </th>
                    {cells.map((cell, x) => (
                      <td key={x} className="border-b border-r border-border p-0">
                        <CellField
                          name={cellName(y, x)}
                          cell={cell}
                          locale={i18n.language}
                          result={
                            typeof cell === 'number'
                              ? formatNumber(cell, sheet.columns[x].format)
                              : shownResult(results.data, y, x)
                          }
                          onChange={(next) => setSheet(withCell(sheet, y, x, next))}
                          onPaste={(text) => setSheet(paste(sheet, y, x, text, i18n.language))}
                          onMove={(by) => focus(y + by, x)}
                        />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
            {sizes.map(([what, count, most, change]) => (
              <div key={what} className="flex items-center gap-2">
                <span className="text-sm">{t(`sheet.${what}`, { count })}</span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={count === 1}
                  aria-label={t(`sheet.fewer.${what}`)}
                  onClick={() => setSheet(change(sheet, count - 1))}
                >
                  −
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={count === most}
                  aria-label={t(`sheet.more.${what}`)}
                  onClick={() => setSheet(change(sheet, count + 1))}
                >
                  +
                </Button>
              </div>
            ))}
          </div>
          <p className="text-xs text-muted-foreground">{t('sheet.help')}</p>
          {(problem !== null || results.isError) && (
            <p role="alert" className="text-xs text-destructive">
              {problem ?? errorText(results.error)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={isSaving}>
              {t('common:save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function shownResult(block: TableBlock | undefined, row: number, column: number): string {
  const value = block?.rows[row]?.[columnName(column)];
  if (typeof value === 'number') return formatNumber(value, block?.columns[column]?.format);
  return typeof value === 'string' ? value : '';
}

interface CellProps {
  name: string;
  cell: SheetCell;
  locale: string;
  /** As the dashboard will show it. */
  result: string;
  onChange: (cell: SheetCell) => void;
  onPaste: (text: string) => void;
  onMove: (rows: number) => void;
}

/** It shows the result, and what was written while somebody is in it. */
function CellField({ name, cell, locale, result, onChange, onPaste, onMove }: CellProps) {
  const { t } = useTranslation('dash');
  const [text, setText] = useState<string | null>(null);
  const isFormula = typeof cell === 'string' && cell.startsWith('=');
  const isProblem = isFormula && result.startsWith('#');

  const leave = (event: KeyboardEvent<HTMLInputElement>) => {
    const by = { Enter: event.shiftKey ? -1 : 1, ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (by === undefined || event.nativeEvent.isComposing) return;
    event.preventDefault(); // Enter would save the whole sheet
    onMove(by);
  };

  return (
    <input
      data-cell={name}
      className={`h-9 w-full bg-transparent px-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring ${
        typeof cell === 'number' || isFormula ? 'text-right tabular-nums' : ''
      } ${isProblem ? 'text-destructive' : ''}`}
      value={text ?? (isFormula || typeof cell === 'number' ? result : writeCell(cell, locale))}
      maxLength={MAX_CELL}
      aria-label={isFormula ? t('sheet.formulaIn', { name, formula: cell }) : name}
      onFocus={() => setText(writeCell(cell, locale))}
      onBlur={() => setText(null)}
      onChange={(event) => {
        setText(event.target.value);
        onChange(readCell(event.target.value, locale));
      }}
      onPaste={(event) => {
        const copied = event.clipboardData.getData('text/plain');
        if (!/[\t\n]/.test(copied.trimEnd())) return;
        event.preventDefault();
        setText(null);
        onPaste(copied);
      }}
      onKeyDown={leave}
    />
  );
}
