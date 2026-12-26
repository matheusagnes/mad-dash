/** The tables and the columns that a snippet asks for, before it goes into the query. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useBuilderSchema } from '@/features/widgets/queries';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { useWriteSnippet } from '../queries';
import type { SnippetParam, SqlSnippet } from '../types';

export function SnippetNames({
  snippet,
  dataSourceUlid,
  onWritten,
  onClose,
}: {
  snippet: SqlSnippet;
  dataSourceUlid: string;
  onWritten: (sql: string, values: SnippetParam[]) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation('sql');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const id = useId();
  const [names, setNames] = useState<Record<string, string>>({});
  const schema = useBuilderSchema(dataSourceUlid);
  const write = useWriteSnippet();

  const asked = snippet.params.filter((param) => param.kind !== 'value');
  const tables = schema.data?.schema.tables ?? [];
  const chosenTables = asked.flatMap((param) =>
    param.kind === 'table' && names[param.name] ? [names[param.name]] : [],
  );
  // The columns are of the tables that were chosen here, when the snippet asks for some.
  const from =
    chosenTables.length > 0 ? tables.filter((t) => chosenTables.includes(t.name)) : tables;
  const columns = [...new Set(from.flatMap((table) => table.columns.map((column) => column.name)))];

  const choose = (param: SnippetParam, name: string) =>
    setNames((before) => {
      const next = { ...before, [param.name]: name };
      if (param.kind !== 'table') return next;
      // A column of the other table is not one of this.
      for (const other of asked) if (other.kind === 'column') delete next[other.name];
      return next;
    });
  const submit = () =>
    write.mutate(
      { ulid: snippet.ulid, dataSourceUlid, names },
      { onSuccess: ({ sql, params }) => onWritten(sql, params) },
    );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('snippets.names.title', { name: snippet.name })}</DialogTitle>
          <DialogDescription>{t('snippets.names.description')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            submit();
          }}
        >
          {asked.map((param) => (
            <div key={param.name} className="flex flex-col gap-1.5">
              <Label id={`${id}-${param.name}`}>{param.label || param.name}</Label>
              <Select
                value={names[param.name] ?? ''}
                onValueChange={(name) => choose(param, name)}
                disabled={schema.isPending}
              >
                <SelectTrigger aria-labelledby={`${id}-${param.name}`}>
                  <SelectValue placeholder={t(`snippets.names.${param.kind}`)} />
                </SelectTrigger>
                <SelectContent>
                  {(param.kind === 'table' ? tables.map((table) => table.name) : columns).map(
                    (name) => (
                      <SelectItem key={name} value={name}>
                        {name}
                      </SelectItem>
                    ),
                  )}
                </SelectContent>
              </Select>
            </div>
          ))}
          {(schema.isError || write.isError) && (
            <p role="alert" className="text-sm text-destructive">
              {write.error instanceof ApiError
                ? tErrors(errorKey(write.error), { defaultValue: write.error.message })
                : t('snippets.names.failed')}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {tCommon('cancel')}
            </Button>
            <Button
              type="submit"
              disabled={write.isPending || asked.some((param) => !names[param.name])}
            >
              {t('snippets.names.insert')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
