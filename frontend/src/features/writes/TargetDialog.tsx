/** Opens one table or procedure for writing: which fields, with which limits, and by whom. */
import { Plus, X } from 'lucide-react';
import { useId, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { groupName } from '@/features/access/group-name';
import { useAccess } from '@/features/access/queries';
import { useDatasourceSchema } from '@/features/datasources/queries';
import { useOrganizationMembers } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import type { WriteField } from '@/shared/writes/types';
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
import { Label } from '@/shared/ui/label';
import type { ListedTarget } from './api';
import { useSaveWriteTarget } from './queries';

interface Props {
  source: string;
  kind: 'table' | 'procedure';
  target?: ListedTarget;
  /** What is open already, which cannot be opened twice. */
  taken: string[];
  onClose: () => void;
}

const KINDS = [
  'text',
  'integer',
  'number',
  'boolean',
  'date',
  'datetime',
  'moment',
  'time',
  'uuid',
  'json',
] as const;

const selectCls =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** What is typed of the limits, which are only numbers when they are sent. */
interface DraftField {
  name: string;
  label: string;
  help: string;
  kind: WriteField['kind'];
  change: WriteField['change'];
  required: boolean;
  secret: boolean;
  options: string;
  min: string;
  max: string;
  maxLength: string;
}

const draftOf = (field: Partial<WriteField> & { name: string }): DraftField => ({
  name: field.name,
  label: field.label ?? field.name,
  help: field.help ?? '',
  kind: field.kind ?? 'text',
  change: field.change ?? 'never',
  required: field.required ?? false,
  secret: field.secret ?? false,
  options: field.options?.join('\n') ?? '',
  min: field.min?.toString() ?? '',
  max: field.max?.toString() ?? '',
  maxLength: field.maxLength?.toString() ?? '',
});

const numberOf = (text: string) => (text.trim() === '' ? null : Number(text.replace(',', '.')));

function fieldOf(draft: DraftField): Partial<WriteField> {
  const options = draft.options
    .split('\n')
    .map((option) => option.trim())
    .filter(Boolean);
  const sent = {
    name: draft.name.trim(),
    label: draft.label.trim() || draft.name.trim(),
    help: draft.help.trim() || null,
    kind: draft.kind,
    change: draft.change,
    required: draft.required,
    secret: draft.secret,
    options: options.length > 0 ? options : null,
    min: numberOf(draft.min),
    max: numberOf(draft.max),
    maxLength: numberOf(draft.maxLength),
  };
  return Object.fromEntries(Object.entries(sent).filter(([, value]) => value !== null));
}

export function TargetDialog({ source, kind, target, taken, onClose }: Props) {
  const { t } = useTranslation('writing');
  const id = useId();
  const saved = target?.settings;
  const schema = useDatasourceSchema(source);
  const access = useAccess('datasources', source);
  const members = useOrganizationMembers();
  const save = useSaveWriteTarget(target?.ulid);
  const isTable = kind === 'table';

  const [subject, setSubject] = useState(saved?.subject ?? '');
  const [name, setName] = useState(target?.name ?? '');
  const [description, setDescription] = useState(target?.description ?? '');
  const [fields, setFields] = useState<DraftField[]>(() => saved?.fields.map(draftOf) ?? []);
  const [can, setCan] = useState({
    canCreate: saved?.canCreate ?? false,
    canUpdate: saved?.canUpdate ?? true,
    canDelete: saved?.canDelete ?? false,
  });
  const [embeds, setEmbeds] = useState(saved?.embeds ?? false);
  const [mostRows, setMostRows] = useState(String(saved?.mostRows ?? 50));
  const [users, setUsers] = useState(() => saved?.users.map(({ ulid }) => ulid) ?? []);
  const [groups, setGroups] = useState(() => saved?.groups.map(({ ulid }) => ulid) ?? []);

  const tables = (schema.data?.schema.tables ?? []).filter(
    ({ type, columns, name }) =>
      type === 'table' &&
      columns.some(({ isPrimary }) => isPrimary) &&
      (name === subject || !taken.includes(name)),
  );
  const table = tables.find((one) => one.name === subject);
  const isKey = (column: string) =>
    table?.columns.some((one) => one.name === column && one.isPrimary) ??
    saved?.fields.some((one) => one.name === column && one.key) ??
    false;

  const pick = (chosen: string) => {
    setSubject(chosen);
    if (name === '' || name === subject) setName(chosen);
    const found = tables.find((one) => one.name === chosen);
    // The key tells which row it is, so it always goes.
    setFields((found?.columns ?? []).filter(({ isPrimary }) => isPrimary).map(draftOf));
  };
  const change = (at: number, patch: Partial<DraftField>) =>
    setFields((now) => now.map((field, i) => (i === at ? { ...field, ...patch } : field)));
  const toggle = (list: string[], one: string) =>
    list.includes(one) ? list.filter((other) => other !== one) : [...list, one];

  const submit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate(
      {
        ...(target ? {} : { dataSourceUlid: source, kind, subject: subject.trim() }),
        name: name.trim(),
        description: description.trim() || null,
        ...can,
        embeds,
        mostRows: Number(mostRows) || 1,
        fields: fields.map(fieldOf),
        userIds: users,
        groupIds: groups,
      },
      { onSuccess: onClose },
    );
  };
  const refused = save.error instanceof ApiError ? save.error.details : undefined;
  const reason = typeof refused?.reason === 'string' ? refused.reason : '';
  const canSave =
    name.trim() !== '' &&
    subject.trim() !== '' &&
    (!isTable || Object.values(can).some(Boolean)) &&
    fields.every((field) => field.name.trim() !== '');

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[90vh] max-w-2xl flex-col overflow-hidden">
        <DialogHeader>
          <DialogTitle>
            {t(target ? 'target.edit' : isTable ? 'targets.addTable' : 'targets.addProcedure')}
          </DialogTitle>
          <DialogDescription>
            {t(isTable ? 'target.tableHint' : 'target.procedureHint')}
          </DialogDescription>
        </DialogHeader>
        <form
          id={id}
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pe-1"
          onSubmit={submit}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <Field id={`${id}-subject`} label={t(isTable ? 'target.table' : 'target.procedure')}>
              {target || !isTable ? (
                <Input
                  id={`${id}-subject`}
                  value={subject}
                  maxLength={140}
                  readOnly={target !== undefined}
                  placeholder={isTable ? undefined : 'schema.name'}
                  onChange={(event) => setSubject(event.target.value)}
                />
              ) : (
                <select
                  id={`${id}-subject`}
                  className={selectCls}
                  value={subject}
                  onChange={(event) => pick(event.target.value)}
                >
                  <option value="">
                    {t(schema.isPending ? 'common:loading' : 'target.pickTable')}
                  </option>
                  {tables.map((one) => (
                    <option key={one.name} value={one.name}>
                      {one.name}
                    </option>
                  ))}
                </select>
              )}
            </Field>
            <Field id={`${id}-name`} label={t('target.name')}>
              <Input
                id={`${id}-name`}
                value={name}
                maxLength={160}
                onChange={(event) => setName(event.target.value)}
              />
            </Field>
          </div>
          {!target && isTable && schema.isError && (
            <p role="alert" className="text-sm text-destructive">
              {errorText(schema.error)}
            </p>
          )}
          <Field id={`${id}-description`} label={t('target.description')}>
            <Input
              id={`${id}-description`}
              value={description}
              maxLength={1000}
              onChange={(event) => setDescription(event.target.value)}
            />
          </Field>

          {isTable && (
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 text-sm font-medium">{t('target.allows')}</legend>
              <div className="flex flex-wrap gap-4">
                {(['canCreate', 'canUpdate', 'canDelete'] as const).map((what) => (
                  <Check
                    key={what}
                    label={t(`target.${what}`)}
                    checked={can[what]}
                    onChange={(on) => setCan({ ...can, [what]: on })}
                  />
                ))}
              </div>
              <div className="flex items-center gap-2 text-sm">
                <Label htmlFor={`${id}-most`}>{t('target.mostRows')}</Label>
                <Input
                  id={`${id}-most`}
                  type="number"
                  min={1}
                  max={500}
                  className="w-24"
                  value={mostRows}
                  onChange={(event) => setMostRows(event.target.value)}
                />
              </div>
            </fieldset>
          )}

          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-medium">
              {t(isTable ? 'target.fields' : 'target.parameters')}
            </legend>
            <p className="text-xs text-muted-foreground">
              {t(isTable ? 'target.fieldsHint' : 'target.parametersHint')}
            </p>
            {fields.map((field, at) => (
              <FieldEditor
                key={at}
                field={field}
                isTable={isTable}
                isKey={isTable && isKey(field.name)}
                onChange={(patch) => change(at, patch)}
                onRemove={() => setFields((now) => now.filter((_, i) => i !== at))}
              />
            ))}
            {isTable ? (
              table && (
                <select
                  aria-label={t('target.addField')}
                  className={selectCls}
                  value=""
                  onChange={(event) =>
                    setFields([
                      ...fields,
                      draftOf({
                        name: event.target.value,
                        change: 'always',
                        // A new row without it fails, unless the database fills it in: a person
                        // who knows that takes the mark away.
                        required: !table.columns.find(({ name }) => name === event.target.value)
                          ?.allowNull,
                      }),
                    ])
                  }
                >
                  <option value="">{t('target.addField')}</option>
                  {table.columns
                    .filter(({ name }) => !fields.some((field) => field.name === name))
                    .map(({ name }) => (
                      <option key={name} value={name}>
                        {name}
                      </option>
                    ))}
                </select>
              )
            ) : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="self-start"
                onClick={() => setFields([...fields, draftOf({ name: '', change: 'always' })])}
              >
                <Plus aria-hidden className="h-4 w-4" /> {t('target.addParameter')}
              </Button>
            )}
          </fieldset>

          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-medium">{t('target.people')}</legend>
            <p className="text-xs text-muted-foreground">{t('target.peopleHint')}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <Chosen
                label={t('target.groups')}
                empty={t('target.noGroups')}
                all={(access.data?.availableGroups ?? []).map((group) => ({
                  ulid: group.ulid,
                  name: groupName(group),
                }))}
                chosen={groups}
                onToggle={(one) => setGroups(toggle(groups, one))}
              />
              <Chosen
                label={t('target.members')}
                empty={t('common:loading')}
                all={(members.data ?? []).filter(({ external }) => !external)}
                chosen={users}
                onToggle={(one) => setUsers(toggle(users, one))}
              />
            </div>
          </fieldset>
          <div>
            <Check label={t('target.embeds')} checked={embeds} onChange={setEmbeds} />
            <p className="mt-1 text-xs text-muted-foreground">{t('target.embedsHint')}</p>
          </div>
          {save.isError && (
            <p role="alert" className="text-sm text-destructive">
              {t(`refused.${reason}`, { defaultValue: errorText(save.error) })}
            </p>
          )}
        </form>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form={id} disabled={!canSave || save.isPending}>
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function Field({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  );
}

function Check({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (on: boolean) => void;
}) {
  return (
    <label className="flex cursor-pointer items-center gap-2 text-sm">
      <Checkbox checked={checked} onCheckedChange={(on) => onChange(on === true)} />
      {label}
    </label>
  );
}

function Chosen({
  label,
  empty,
  all,
  chosen,
  onToggle,
}: {
  label: string;
  empty: string;
  all: { ulid: string; name: string }[];
  chosen: string[];
  onToggle: (ulid: string) => void;
}) {
  return (
    <div role="group" aria-label={label} className="flex min-w-0 flex-col gap-1.5">
      <span className="text-xs font-medium">{label}</span>
      <ul className="max-h-40 overflow-y-auto rounded-md border border-border p-2">
        {all.length === 0 && <li className="text-xs text-muted-foreground">{empty}</li>}
        {all.map(({ ulid, name }) => (
          <li key={ulid} className="py-1">
            <Check label={name} checked={chosen.includes(ulid)} onChange={() => onToggle(ulid)} />
          </li>
        ))}
      </ul>
    </div>
  );
}

function FieldEditor({
  field,
  isTable,
  isKey,
  onChange,
  onRemove,
}: {
  field: DraftField;
  isTable: boolean;
  isKey: boolean;
  onChange: (patch: Partial<DraftField>) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('writing');
  const id = useId();
  return (
    <div className="flex flex-col gap-2 rounded-md border border-border p-3">
      <div className="flex items-end gap-2">
        <div className="grid min-w-0 flex-1 gap-2 sm:grid-cols-3">
          <Field id={`${id}-name`} label={t(isTable ? 'field.column' : 'field.parameter')}>
            <Input
              id={`${id}-name`}
              className="font-mono"
              value={field.name}
              maxLength={64}
              readOnly={isTable}
              onChange={(event) => onChange({ name: event.target.value })}
            />
          </Field>
          <Field id={`${id}-label`} label={t('field.label')}>
            <Input
              id={`${id}-label`}
              value={field.label}
              maxLength={160}
              onChange={(event) => onChange({ label: event.target.value })}
            />
          </Field>
          {isTable ? (
            <Field id={`${id}-change`} label={t('field.change')}>
              <select
                id={`${id}-change`}
                className={selectCls}
                value={field.change}
                onChange={(event) =>
                  onChange({ change: event.target.value as WriteField['change'] })
                }
              >
                <option value="never">{t('field.never')}</option>
                <option value="create">{t('field.create')}</option>
                {!isKey && <option value="always">{t('field.always')}</option>}
              </select>
            </Field>
          ) : (
            <Field id={`${id}-kind`} label={t('field.kind')}>
              <select
                id={`${id}-kind`}
                className={selectCls}
                value={field.kind}
                onChange={(event) => onChange({ kind: event.target.value as WriteField['kind'] })}
              >
                {KINDS.map((kind) => (
                  <option key={kind} value={kind}>
                    {t(`kind.${kind}`)}
                  </option>
                ))}
              </select>
            </Field>
          )}
        </div>
        {isKey ? (
          <span className="pb-2 text-xs text-muted-foreground">{t('field.key')}</span>
        ) : (
          <Button
            type="button"
            size="icon"
            variant="outline"
            aria-label={t('field.remove', { name: field.name })}
            onClick={onRemove}
          >
            <X aria-hidden className="h-4 w-4" />
          </Button>
        )}
      </div>
      <details>
        <summary className="cursor-pointer text-xs text-muted-foreground">
          {t('field.limits')}
        </summary>
        <div className="mt-2 grid gap-2 sm:grid-cols-3">
          {(['min', 'max', 'maxLength'] as const).map((limit) => (
            <Field key={limit} id={`${id}-${limit}`} label={t(`field.${limit}`)}>
              <Input
                id={`${id}-${limit}`}
                inputMode="decimal"
                value={field[limit]}
                onChange={(event) => onChange({ [limit]: event.target.value })}
              />
            </Field>
          ))}
          <div className="sm:col-span-3">
            <Field id={`${id}-help`} label={t('field.help')}>
              <Input
                id={`${id}-help`}
                value={field.help}
                maxLength={300}
                onChange={(event) => onChange({ help: event.target.value })}
              />
            </Field>
          </div>
          <div className="sm:col-span-3">
            <Field id={`${id}-options`} label={t('field.options')}>
              <textarea
                id={`${id}-options`}
                rows={3}
                className="w-full rounded-md border border-input bg-background p-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                value={field.options}
                onChange={(event) => onChange({ options: event.target.value })}
              />
            </Field>
          </div>
        </div>
      </details>
      <div className="flex flex-wrap gap-4">
        {field.change !== 'never' && (
          <Check
            label={t('field.required')}
            checked={field.required}
            onChange={(required) => onChange({ required })}
          />
        )}
        {!isTable && (
          <Check
            label={t('field.secret')}
            checked={field.secret}
            onChange={(secret) => onChange({ secret })}
          />
        )}
      </div>
    </div>
  );
}
