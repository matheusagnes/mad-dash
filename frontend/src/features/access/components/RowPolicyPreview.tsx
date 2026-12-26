import { useEffect, useRef, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { api } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import {
  rowPolicyPath,
  type RowPolicyDocument,
  type RowPolicyPreview as Preview,
  type RowRule,
} from '../row-policy';

export function RowPolicyPreview({
  document: doc,
  rules,
  reviewToken,
  disabled,
  onBusy,
  onError,
}: {
  document: RowPolicyDocument;
  rules: RowRule[];
  reviewToken: string;
  disabled: boolean;
  onBusy: (busy: boolean) => void;
  onError: (error: unknown) => void;
}) {
  const { t } = useTranslation('settings');
  const [person, setPerson] = useState('');
  const [tableIndex, setTableIndex] = useState('0');
  const trigger = useRef<HTMLButtonElement>(null);
  const restoreFocus = useRef(false);
  const preview = useMutation({
    mutationFn: () =>
      api.post<Preview>(`${rowPolicyPath(doc.source.ulid)}/preview`, {
        rules,
        baseline: doc.baseline,
        reviewToken,
        person,
        tableIndex: Number(tableIndex),
      }),
    onMutate: () => {
      restoreFocus.current = true;
      onBusy(true);
      onError(null);
    },
    onError: (error) => {
      restoreFocus.current = false;
      onError(error);
    },
    onSettled: () => onBusy(false),
  });
  useEffect(() => {
    // Disabling the fieldset while querying removes native keyboard focus.
    // Restore the initiating control once; failures keep the error's focus.
    if (preview.isSuccess && !disabled && restoreFocus.current) {
      restoreFocus.current = false;
      trigger.current?.focus();
    }
  }, [preview.isSuccess, disabled]);
  if (rules.length === 0 || !doc.schemaAvailable) return null;
  const result = preview.isSuccess ? preview.data : null;
  const cell = (value: unknown) =>
    value === null
      ? '—'
      : typeof value === 'object'
        ? t('rowPolicy.preview.binary')
        : String(value);
  return (
    <section
      aria-label={t('rowPolicy.preview.title')}
      className="min-w-0 space-y-3 rounded-lg border bg-muted/20 p-3"
    >
      <h4 className="font-semibold">{t('rowPolicy.preview.title')}</h4>
      <p className="text-sm text-muted-foreground">{t('rowPolicy.preview.hint')}</p>
      <fieldset
        disabled={disabled || preview.isPending}
        className="flex min-w-0 flex-wrap items-end gap-3"
      >
        <label className="min-w-0 flex-1 basis-48 space-y-1 text-sm" htmlFor="row-preview-person">
          <span>{t('rowPolicy.preview.person')}</span>
          <NativeSelect
            id="row-preview-person"
            className="w-full"
            value={person}
            onChange={(e) => {
              setPerson(e.target.value);
              preview.reset();
            }}
          >
            <option value="">{t('rowPolicy.preview.choosePerson')}</option>
            {doc.members
              .filter((member) => member.active)
              .map((member) => (
                <option key={member.ulid} value={member.ulid}>
                  {member.name} · {member.email}
                </option>
              ))}
          </NativeSelect>
        </label>
        <label className="min-w-0 flex-1 basis-40 space-y-1 text-sm" htmlFor="row-preview-table">
          <span>{t('rowPolicy.preview.table')}</span>
          <NativeSelect
            id="row-preview-table"
            className="w-full"
            value={tableIndex}
            onChange={(e) => {
              setTableIndex(e.target.value);
              preview.reset();
            }}
          >
            {rules.map((rule, index) => (
              <option key={index} value={index}>
                {rule.schema ? `${rule.schema}.` : ''}
                {rule.name}
              </option>
            ))}
          </NativeSelect>
        </label>
        <Button
          ref={trigger}
          type="button"
          variant="outline"
          disabled={!person}
          onClick={() => preview.mutate()}
        >
          {t(preview.isPending ? 'rowPolicy.preview.loading' : 'rowPolicy.preview.run')}
        </Button>
      </fieldset>
      {preview.isPending && (
        <p role="status" className="text-sm">
          {t('rowPolicy.preview.loading')}
        </p>
      )}
      {result && (
        <>
          <div role="status" className="space-y-1 text-sm">
            <p>{t(`rowPolicy.preview.modes.${result.mode}`)}</p>
            <p>
              {t('rowPolicy.preview.count', {
                count: result.meta.rowCount,
                limit: result.meta.limit,
              })}
            </p>
            {result.rows.length === 0 &&
              !['no_resource_access', 'no_column'].includes(result.mode) && (
                <p>{t('rowPolicy.preview.empty')}</p>
              )}
            {result.meta.truncated && <p>{t('rowPolicy.preview.truncated')}</p>}
            {result.meta.truncatedCells && <p>{t('rowPolicy.preview.truncatedCells')}</p>}
          </div>
          {result.rows.length > 0 && (
            <div
              className="max-h-72 overflow-auto rounded-md border"
              tabIndex={0}
              role="region"
              aria-label={t('rowPolicy.preview.sample')}
            >
              <table className="w-full text-left text-sm">
                <caption className="sr-only">{t('rowPolicy.preview.sample')}</caption>
                <thead className="sticky top-0 bg-muted">
                  <tr>
                    {result.columns.map((column, index) => (
                      <th
                        key={index}
                        scope="col"
                        className="whitespace-nowrap border-b px-3 py-2 font-medium"
                      >
                        {column.name}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {result.rows.map((row, index) => (
                    <tr key={index}>
                      {row.map((value, column) => (
                        <td
                          key={column}
                          className="max-w-80 whitespace-pre-wrap break-words border-b px-3 py-2"
                        >
                          {cell(value)}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  );
}
