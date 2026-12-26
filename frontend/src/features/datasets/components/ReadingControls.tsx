/**
 * What the values of a column are when its type in the database does not say: another type for
 * the field, or the fields that are inside of a JSON document.
 */
import { Loader2 } from 'lucide-react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { datasetsApi } from '../api';
import { uniqueIdentifier } from '../lib/definition';
import {
  documentFields,
  fieldsInside,
  isPath,
  notRead,
  readingsOf,
  typeAndReading,
  type DocumentField,
  type ReadAs,
} from '../lib/readings';
import { toWireDefinition, useModelStore } from '../model-store';
import { FIELD_TYPES, type ColumnField, type FieldType } from '../types';
import { NativeSelect } from './NativeSelect';

const INSIDE = 'inside';

export function ReadingOptions({ native }: { native: FieldType }) {
  const { t } = useTranslation('models');
  return (
    <>
      {readingsOf(native).map(({ type, read }) => (
        <option key={`${type}|${read}`} value={`${type}|${read}`}>
          {t(`types.${type}`)} · {t(`readings.${read}`)}
        </option>
      ))}
    </>
  );
}

export function readAsOf(value: string): ReadAs | null {
  const [type, read] = value.split('|');
  return read === undefined ? null : ({ type, read } as ReadAs);
}

/** The type of a field, and what else its column can be read as. */
export function FieldTypeSelect({ field, native }: { field: ColumnField; native: FieldType }) {
  const { t } = useTranslation('models');
  const updateField = useModelStore((state) => state.updateField);
  const [open, setOpen] = useState(false);

  const choose = (value: string) => {
    if (value === INSIDE) {
      setOpen(true);
      return;
    }
    const next: ColumnField = { ...field, type: native };
    delete next.read;
    // What it means was chosen for the other type.
    delete next.semanticType;
    delete next.formatOptions;
    updateField(field.name, { ...next, ...typeAndReading(native, readAsOf(value)) });
  };

  return (
    <>
      <NativeSelect
        className="h-8 w-48"
        value={field.read ? `${field.type}|${field.read}` : ''}
        title={t('readings.title')}
        aria-label={t('readings.for', { name: field.name })}
        onChange={(event) => choose(event.target.value)}
      >
        <option value="">{t(`types.${native}`)}</option>
        <ReadingOptions native={native} />
        {native === 'string' && <option value={INSIDE}>{t('readings.open')}</option>}
      </NativeSelect>
      {field.read && <NotRead field={field} />}
      {open && <DocumentDialog field={field} onClose={() => setOpen(false)} />}
    </>
  );
}

/**
 * How many of the first values are nothing when they are read this way. A few are the mistakes that
 * every old system has, and many say that the days and the months were changed for each other.
 */
function NotRead({ field }: { field: ColumnField }) {
  const { t } = useTranslation('models');
  const ulid = useModelStore((state) => state.datasetUlid);
  const mode = useModelStore((state) => state.mode);
  const draft = useModelStore((state) => state.definition);
  const { data } = useQuery({
    queryKey: ['datasets', ulid, 'not-read', field.table, field.column, field.type, field.read],
    enabled: Boolean(ulid),
    retry: false,
    queryFn: async () => {
      const name = uniqueIdentifier(
        'as_written',
        draft.fields.map((entry) => entry.name),
      );
      const { table, column } = field;
      const written = { name, label: name, type: 'string', table, column } as const;
      const answer = await datasetsApi.preview(
        ulid as string,
        {
          dimensions: [name, field.name],
          metrics: [],
          filters: [{ field: name, op: 'is_not_null' }],
          limit: 100,
        },
        toWireDefinition({ ...draft, fields: [...draft.fields, written] }, mode),
      );
      return notRead(answer.data.rows);
    },
  });
  if (!data?.values.length) return null;
  return (
    <p role="status" className="order-last basis-full text-xs text-amber-700 dark:text-amber-400">
      {t('readings.notRead', {
        some: data.values.length,
        all: data.of,
        example: data.values.slice(0, 3).join(' · '),
      })}
    </p>
  );
}

/** The fields of some documents of the column, read with the draft as it is. */
function useDocumentFields(field: ColumnField) {
  const ulid = useModelStore((state) => state.datasetUlid);
  const mode = useModelStore((state) => state.mode);
  const draft = useModelStore((state) => state.definition);
  const reading = useMutation({
    mutationFn: async () => {
      // As a text, because databases cannot group by a document.
      const name = uniqueIdentifier(
        'document_text',
        draft.fields.map((entry) => entry.name),
      );
      const text = {
        name,
        label: name,
        type: 'string',
        expression: `cast(${field.name} as text)`,
      } as const;
      const answer = await datasetsApi.preview(
        ulid as string,
        {
          dimensions: [name],
          metrics: [],
          filters: [{ field: name, op: 'is_not_null' }],
          limit: 100,
        },
        toWireDefinition({ ...draft, fields: [...draft.fields, text] }, mode),
      );
      return documentFields(answer.data.rows.map((row) => row[0]));
    },
  });
  return { ...reading, canRead: Boolean(ulid) };
}

function DocumentDialog({ field, onClose }: { field: ColumnField; onClose: () => void }) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const addField = useModelStore((state) => state.addField);
  const { mutate, data: found, isPending, error, canRead } = useDocumentFields(field);
  const [chosen, setChosen] = useState<string[]>([]);
  const [path, setPath] = useState('');
  const [type, setType] = useState<FieldType>('string');

  useEffect(() => {
    if (canRead) mutate();
  }, [canRead, mutate]);

  const already = new Set(
    fields.flatMap((entry) =>
      'path' in entry && entry.path && entry.table === field.table && entry.column === field.column
        ? [entry.path]
        : [],
    ),
  );
  const written = path.trim();
  const wrong = written !== '' && !isPath(written);

  const add = () => {
    const wanted: DocumentField[] = (found ?? []).filter((entry) => chosen.includes(entry.path));
    if (written !== '' && !chosen.includes(written)) wanted.push({ path: written, type });
    for (const made of fieldsInside(
      field,
      wanted.filter((entry) => !already.has(entry.path)),
      fields.map((entry) => entry.name),
    )) {
      addField(made);
    }
    onClose();
  };

  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('documents.title', { name: field.label })}</DialogTitle>
          <DialogDescription>{t('documents.description')}</DialogDescription>
        </DialogHeader>
        <div className="flex max-h-[50vh] flex-col gap-3 overflow-y-auto">
          {isPending && (
            <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
              {t('documents.reading')}
            </p>
          )}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {errorText(error)}
            </p>
          )}
          {!canRead && <p className="text-sm text-muted-foreground">{t('documents.saveFirst')}</p>}
          {found?.length === 0 && (
            <p className="text-sm text-muted-foreground">{t('documents.empty')}</p>
          )}
          {found && found.length > 0 && (
            <ul className="flex flex-col gap-1">
              {found.map((entry) => (
                <li key={entry.path}>
                  <label className="flex items-center gap-3 rounded-md border border-border px-3 py-2">
                    <Checkbox
                      checked={already.has(entry.path) || chosen.includes(entry.path)}
                      disabled={already.has(entry.path)}
                      onCheckedChange={(checked) =>
                        setChosen((current) =>
                          checked === true
                            ? [...current, entry.path]
                            : current.filter((one) => one !== entry.path),
                        )
                      }
                    />
                    <span className="min-w-0 flex-1 break-all font-mono text-xs">{entry.path}</span>
                    <span className="text-xs text-muted-foreground">
                      {t(`types.${entry.type}`)}
                    </span>
                  </label>
                </li>
              ))}
            </ul>
          )}
        </div>
        <div className="flex flex-col gap-1">
          <div className="flex flex-wrap gap-2">
            <Input
              value={path}
              placeholder="address.city"
              aria-label={t('documents.path')}
              aria-invalid={wrong}
              onChange={(event) => setPath(event.target.value)}
              className="min-w-40 flex-1 font-mono text-xs"
            />
            <NativeSelect
              value={type}
              aria-label={t('documents.type')}
              onChange={(event) => setType(event.target.value as FieldType)}
            >
              {FIELD_TYPES.map((option) => (
                <option key={option} value={option}>
                  {t(`types.${option}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
          <p className={wrong ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'}>
            {t(wrong ? 'documents.pathWrong' : 'documents.pathHint')}
          </p>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common:cancel')}
          </Button>
          <Button disabled={wrong || (chosen.length === 0 && written === '')} onClick={add}>
            {t('documents.add')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
