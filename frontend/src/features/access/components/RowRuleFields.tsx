import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useAttributeNames } from '../attributes';
import { groupName } from '../group-name';
import { draftGrant, type DraftGrant, type DraftRule, type RowPolicyDocument } from '../row-policy';

/** What people read of one table: which rows, and which columns are hidden from them. */
export function RowRuleFields({
  number,
  rule,
  document: doc,
  onChange,
  onRemove,
}: {
  number: number;
  rule: DraftRule;
  document: RowPolicyDocument;
  onChange: (patch: Partial<DraftRule>) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation('settings');
  const table = doc.tables.find((table) => table.name === rule.name);
  const id = `row-rule-${rule.key}`;
  return (
    <section className="min-w-0 space-y-3 rounded-lg border p-3" aria-label={rule.name}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="min-w-0 break-all font-semibold">
          {number}. {rule.name}
        </h3>
        <Button size="sm" variant="ghost" onClick={onRemove}>
          {t('rowPolicy.removeTable')}
        </Button>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="min-w-0 space-y-1 text-sm" htmlFor={`${id}-schema`}>
          <span>{t('rowPolicy.schema')}</span>
          <NativeSelect
            id={`${id}-schema`}
            className="w-full"
            value={rule.schema ?? ''}
            onChange={(e) => onChange({ schema: e.target.value || null })}
          >
            <option value="">{t('rowPolicy.defaultSchema')}</option>
            {doc.defaultSchema && <option value={doc.defaultSchema}>{doc.defaultSchema}</option>}
            {rule.schema && rule.schema !== doc.defaultSchema && (
              <option value={rule.schema} disabled>
                {rule.schema} — {t('rowPolicy.unavailable')}
              </option>
            )}
          </NativeSelect>
        </label>
        <label className="min-w-0 space-y-1 text-sm" htmlFor={`${id}-mode`}>
          <span>{t('rowPolicy.mode')}</span>
          <NativeSelect
            id={`${id}-mode`}
            className="w-full"
            value={rule.mode}
            onChange={(e) => onChange({ mode: e.target.value as DraftRule['mode'] })}
          >
            <option value="filter" disabled={table?.type !== 'table'}>
              {t('rowPolicy.filter')}
            </option>
            <option value="chosen">{t('rowPolicy.chosen')}</option>
            <option value="all">{t('rowPolicy.all')}</option>
          </NativeSelect>
        </label>
      </div>
      {rule.mode === 'all' ? (
        <p className="rounded-md bg-amber-500/10 p-3 text-sm">{t('rowPolicy.allHint')}</p>
      ) : rule.mode === 'chosen' ? (
        <WholeTable id={id} rule={rule} document={doc} onChange={onChange} />
      ) : (
        <RowFilter id={id} rule={rule} document={doc} onChange={onChange} />
      )}
      <HiddenColumns id={id} rule={rule} document={doc} onChange={onChange} />
    </section>
  );
}

interface PartProps {
  id: string;
  rule: DraftRule;
  document: RowPolicyDocument;
  onChange: (patch: Partial<DraftRule>) => void;
}

/** Who the whole table is for. */
function WholeTable({ id, rule, document: doc, onChange }: PartProps) {
  const { t } = useTranslation('settings');
  const has = (kind: 'user' | 'group', ulid: string) =>
    rule.grants.some((grant) => grant[kind] === ulid);
  const toggle = (kind: 'user' | 'group', ulid: string) =>
    onChange({
      grants: has(kind, ulid)
        ? rule.grants.filter((grant) => grant[kind] !== ulid)
        : [...rule.grants, draftGrant({ [kind]: ulid, every: true, values: [] })],
    });
  const members = doc.members.filter((member) => member.active || has('user', member.ulid));
  return (
    <div className="space-y-3 text-sm">
      <p className="text-xs text-muted-foreground">{t('rowPolicy.chosenHint')}</p>
      {doc.groups.length > 0 && (
        <fieldset>
          <legend className="font-medium">{t('rowPolicy.groups')}</legend>
          <div className="flex flex-wrap gap-x-4">
            {doc.groups.map((group) => (
              <label key={group.ulid} className="flex min-h-9 items-center gap-2">
                <Checkbox
                  checked={has('group', group.ulid)}
                  onCheckedChange={() => toggle('group', group.ulid)}
                />
                {groupName(group)}
              </label>
            ))}
          </div>
        </fieldset>
      )}
      <label className="block space-y-1" htmlFor={`${id}-person`}>
        <span className="font-medium">{t('rowPolicy.people')}</span>
        <NativeSelect
          id={`${id}-person`}
          className="w-full"
          value=""
          onChange={(event) => event.target.value && toggle('user', event.target.value)}
        >
          <option value="">{t('rowPolicy.addPerson')}</option>
          {members
            .filter((member) => !has('user', member.ulid))
            .map((member) => (
              <option key={member.ulid} value={member.ulid}>
                {member.name} ({member.email})
              </option>
            ))}
        </NativeSelect>
      </label>
      <ul className="flex flex-wrap gap-2">
        {members
          .filter((member) => has('user', member.ulid))
          .map((member) => (
            <li key={member.ulid}>
              <Button
                variant="outline"
                size="sm"
                aria-label={t('rowPolicy.removePerson', { name: member.name })}
                onClick={() => toggle('user', member.ulid)}
              >
                {member.name}
                <X aria-hidden className="h-3.5 w-3.5" />
              </Button>
            </li>
          ))}
      </ul>
      {rule.grants.length === 0 && (
        <p className="text-muted-foreground">{t('rowPolicy.chosenNobody')}</p>
      )}
    </div>
  );
}

function RowFilter({ id, rule, document: doc, onChange }: PartProps) {
  const { t } = useTranslation('settings');
  const attributes = useAttributeNames();
  const columns = doc.tables.find((table) => table.name === rule.name)?.columns ?? [];
  const edit = (key: string, patch: Partial<DraftGrant>) =>
    onChange({
      grants: rule.grants.map((item) => (item.key === key ? { ...item, ...patch } : item)),
    });
  return (
    <>
      <label className="block space-y-1 text-sm" htmlFor={`${id}-column`}>
        <span>{t('rowPolicy.column')}</span>
        <NativeSelect
          id={`${id}-column`}
          className="w-full"
          value={rule.column ?? ''}
          onChange={(e) => onChange({ column: e.target.value })}
        >
          <option value="">{t('rowPolicy.chooseColumn')}</option>
          {columns.map((column) => (
            <option
              key={column.name}
              value={column.name}
              disabled={column.inputKind === 'unsupported'}
            >
              {column.name} · {column.type}
              {column.inputKind === 'unsupported' ? ` — ${t('rowPolicy.unsupported')}` : ''}
            </option>
          ))}
          {rule.column && !columns.some((column) => column.name === rule.column) && (
            <option value={rule.column} disabled>
              {rule.column} — {t('rowPolicy.unavailable')}
            </option>
          )}
        </NativeSelect>
      </label>
      <div className="space-y-1 text-sm">
        <label htmlFor={`${id}-attribute`}>{t('rowPolicy.attribute')}</label>
        <Input
          id={`${id}-attribute`}
          list={`${id}-attributes`}
          aria-describedby={`${id}-attribute-hint`}
          autoComplete="off"
          placeholder={t('rowPolicy.attributePlaceholder')}
          value={rule.attribute ?? ''}
          onChange={(e) => onChange({ attribute: e.target.value })}
        />
        <datalist id={`${id}-attributes`}>
          {attributes.data?.map((attribute) => (
            <option key={attribute.name} value={attribute.name} />
          ))}
        </datalist>
        <p id={`${id}-attribute-hint`} className="text-xs text-muted-foreground">
          {t('rowPolicy.attributeHint')}
        </p>
      </div>
      <p className="text-xs text-muted-foreground">{t('rowPolicy.valuesHint')}</p>
      {rule.grants.map((grant) => (
        <div key={grant.key} className="space-y-2 rounded-md border bg-muted/20 p-3">
          <label className="block space-y-1 text-sm" htmlFor={grant.key}>
            <span>{t('rowPolicy.subject')}</span>
            <NativeSelect
              id={grant.key}
              className="w-full"
              value={grant.user ? `user:${grant.user}` : grant.group ? `group:${grant.group}` : ''}
              onChange={(e) => {
                const [kind, ulid] = e.target.value.split(':');
                edit(grant.key, {
                  user: kind === 'user' ? ulid : undefined,
                  group: kind === 'group' ? ulid : undefined,
                });
              }}
            >
              <option value="">{t('rowPolicy.chooseSubject')}</option>
              <optgroup label={t('rowPolicy.people')}>
                {doc.members.map((member) => (
                  <option key={member.ulid} value={`user:${member.ulid}`} disabled={!member.active}>
                    {member.name} ({member.email})
                    {!member.active ? ` — ${t('rowPolicy.inactive')}` : ''}
                  </option>
                ))}
              </optgroup>
              <optgroup label={t('rowPolicy.groups')}>
                {doc.groups.map((group) => (
                  <option key={group.ulid} value={`group:${group.ulid}`}>
                    {groupName(group)}
                  </option>
                ))}
              </optgroup>
            </NativeSelect>
          </label>
          <label className="flex min-h-9 items-center gap-2 text-sm">
            <Checkbox
              checked={Boolean(grant.every)}
              onCheckedChange={(every) => edit(grant.key, { every: every === true })}
            />
            {t('rowPolicy.every')}
          </label>
          {!grant.every && (
            <label className="block space-y-1 text-sm" htmlFor={`${grant.key}-values`}>
              <span>{t('rowPolicy.values')}</span>
              <textarea
                id={`${grant.key}-values`}
                className="min-h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                value={grant.text}
                onChange={(e) => edit(grant.key, { text: e.target.value })}
              />
            </label>
          )}
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              onChange({ grants: rule.grants.filter((item) => item.key !== grant.key) })
            }
          >
            {t('rowPolicy.removeGrant')}
          </Button>
        </div>
      ))}
      {rule.grants.length === 0 && !rule.attribute && (
        <p className="text-sm text-muted-foreground">{t('rowPolicy.noGrants')}</p>
      )}
      <Button
        variant="outline"
        size="sm"
        onClick={() => onChange({ grants: [...rule.grants, draftGrant({ values: [] })] })}
      >
        {t('rowPolicy.addGrant')}
      </Button>
    </>
  );
}

function HiddenColumns({ id, rule, document: doc, onChange }: PartProps) {
  const { t } = useTranslation('settings');
  const columns = doc.tables.find((table) => table.name === rule.name)?.columns ?? [];
  const edit = (key: string, patch: Partial<DraftRule['hidden'][number]>) =>
    onChange({
      hidden: rule.hidden.map((item) => (item.key === key ? { ...item, ...patch } : item)),
    });
  return (
    <div
      role="group"
      aria-labelledby={`${id}-hidden`}
      className="min-w-0 space-y-3 border-t pt-3 text-sm"
    >
      <h4 id={`${id}-hidden`} className="font-medium">
        {t('rowPolicy.hidden.title')}
      </h4>
      <p className="text-xs text-muted-foreground">{t('rowPolicy.hidden.hint')}</p>
      {rule.hidden.map((hidden) => (
        <div key={hidden.key} className="space-y-2 rounded-md border bg-muted/20 p-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="min-w-0 space-y-1" htmlFor={`${hidden.key}-column`}>
              <span>{t('rowPolicy.hidden.column')}</span>
              <NativeSelect
                id={`${hidden.key}-column`}
                className="w-full"
                value={hidden.column}
                onChange={(e) => edit(hidden.key, { column: e.target.value })}
              >
                <option value="">{t('rowPolicy.chooseColumn')}</option>
                {columns.map((column) => (
                  <option
                    key={column.name}
                    value={column.name}
                    disabled={rule.hidden.some(
                      (other) => other.key !== hidden.key && other.column === column.name,
                    )}
                  >
                    {column.name}
                  </option>
                ))}
                {hidden.column && !columns.some((column) => column.name === hidden.column) && (
                  <option value={hidden.column} disabled>
                    {hidden.column} — {t('rowPolicy.unavailable')}
                  </option>
                )}
              </NativeSelect>
            </label>
            <label className="min-w-0 space-y-1" htmlFor={`${hidden.key}-from`}>
              <span>{t('rowPolicy.hidden.from')}</span>
              <NativeSelect
                id={`${hidden.key}-from`}
                className="w-full"
                value={hidden.everyone ? 'everyone' : 'groups'}
                onChange={(e) =>
                  edit(hidden.key, { everyone: e.target.value === 'everyone', groups: [] })
                }
              >
                <option value="everyone">{t('rowPolicy.hidden.everyone')}</option>
                <option value="groups">{t('rowPolicy.hidden.groups')}</option>
              </NativeSelect>
            </label>
          </div>
          <fieldset className="space-y-1">
            <legend>
              {t(
                hidden.everyone ? 'rowPolicy.hidden.whoStillReads' : 'rowPolicy.hidden.whoDoesNot',
              )}
            </legend>
            {doc.groups.length === 0 && (
              <p className="text-xs text-muted-foreground">{t('rowPolicy.hidden.noGroups')}</p>
            )}
            <div className="flex flex-wrap gap-x-4">
              {doc.groups.map((group) => (
                <label key={group.ulid} className="flex min-h-9 items-center gap-2">
                  <Checkbox
                    checked={hidden.groups.includes(group.ulid)}
                    onCheckedChange={(checked) =>
                      edit(hidden.key, {
                        groups:
                          checked === true
                            ? [...hidden.groups, group.ulid]
                            : hidden.groups.filter((ulid) => ulid !== group.ulid),
                      })
                    }
                  />
                  {groupName(group)}
                </label>
              ))}
            </div>
          </fieldset>
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              onChange({ hidden: rule.hidden.filter((item) => item.key !== hidden.key) })
            }
          >
            {t('rowPolicy.hidden.remove')}
          </Button>
        </div>
      ))}
      <Button
        variant="outline"
        size="sm"
        onClick={() =>
          onChange({
            hidden: [
              ...rule.hidden,
              { key: crypto.randomUUID(), column: '', everyone: true, groups: [] },
            ],
          })
        }
      >
        {t('rowPolicy.hidden.add')}
      </Button>
    </div>
  );
}
