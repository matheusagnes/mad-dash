/** The fields of each kind of block. What is missing is said by the server, so nothing is refused here. */
import { Plus, X } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { valueOf, type Known } from './columns';
import { OPS, SUMMARIES, UNITS, valuesOf, type Block, type Condition } from './flow';

const TEXT =
  'w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

interface FieldsProps {
  block: Block;
  /** The columns of what it reads, or null when they are not known: then the names are typed. */
  before: Known[] | null;
  /** The ones of the second place of a join. */
  beside: Known[] | null;
  onChange: (edited: Partial<Block>) => void;
}

const changed = <T,>(all: T[], at: number, edited: Partial<T>) =>
  all.map((one, i) => (i === at ? { ...one, ...edited } : one));
const without = <T,>(all: T[], at: number) => all.filter((_, i) => i !== at);

const isList = (op: string) => op === 'in' || op === 'not_in';

export function BlockFields(props: FieldsProps) {
  switch (props.block.kind) {
    case 'filter':
      return <FilterFields {...props} />;
    case 'columns':
      return (
        <ColumnRows
          columns={props.block.columns ?? []}
          known={props.before}
          taken={[]}
          onChange={(columns) => props.onChange({ columns })}
        />
      );
    case 'calculate':
      return <CalculateFields {...props} />;
    case 'join':
      return <JoinFields {...props} />;
    case 'group':
      return <GroupFields {...props} />;
    case 'sql':
      return <SqlFields {...props} />;
    case 'table':
      return null;
  }
}

/** The name of a column: one of a list, and any other while the list is not known. */
function ColumnInput({
  label,
  value,
  known,
  onChange,
}: {
  label: string;
  value: string;
  known: Known[] | null;
  onChange: (name: string) => void;
}) {
  const { t } = useTranslation('transforms');
  if (!known) {
    return (
      <Input
        aria-label={label}
        placeholder={label}
        maxLength={63}
        value={value}
        className="min-w-0"
        onChange={(event) => onChange(event.target.value)}
      />
    );
  }
  const isThere = known.some(({ name }) => name === value);
  return (
    <NativeSelect
      aria-label={label}
      className="w-full min-w-0"
      value={value}
      onChange={(event) => onChange(event.target.value)}
    >
      <option value="" disabled>
        {t('flow.chooseColumn')}
      </option>
      {!isThere && value !== '' && (
        <option value={value}>{t('flow.gone', { column: value })}</option>
      )}
      {known.map(({ name }) => (
        <option key={name} value={name}>
          {name}
        </option>
      ))}
    </NativeSelect>
  );
}

function Row({
  label,
  onRemove,
  children,
}: {
  label: string;
  onRemove: () => void;
  children: React.ReactNode;
}) {
  return (
    <li className="flex items-start gap-2">
      <div className="grid min-w-0 flex-1 gap-2 sm:auto-cols-fr sm:grid-flow-col">{children}</div>
      <Button
        type="button"
        size="icon"
        variant="ghost"
        className="h-9 w-9 shrink-0"
        aria-label={label}
        onClick={onRemove}
      >
        <X aria-hidden className="h-4 w-4" />
      </Button>
    </li>
  );
}

function AddRow({ children, onClick }: { children: React.ReactNode; onClick: () => void }) {
  return (
    <Button type="button" size="sm" variant="outline" className="self-start" onClick={onClick}>
      <Plus aria-hidden className="mr-1 h-3.5 w-3.5" />
      {children}
    </Button>
  );
}

function FilterFields({ block, before, onChange }: FieldsProps) {
  const { t } = useTranslation('transforms');
  const conditions = block.conditions ?? [];
  const typeOf = (name?: string) => before?.find((column) => column.name === name)?.type ?? '';
  const set = (at: number, edited: Condition) =>
    onChange({ conditions: changed(conditions, at, edited) });
  const valuesFrom = (op: string, text: string, type: string) =>
    (isList(op)
      ? text
          .split(',')
          .map((one) => one.trim())
          .filter(Boolean)
      : [text]
    ).map((one) =>
      valueOf(one, op === 'contains' || op === 'starts_with' || op === 'ends_with' ? '' : type),
    );

  return (
    <div className="flex flex-col gap-3">
      {conditions.length > 1 && (
        <NativeSelect
          aria-label={t('flow.filter.which')}
          className="self-start"
          value={block.any ? 'any' : 'all'}
          onChange={(event) => onChange({ any: event.target.value === 'any' })}
        >
          <option value="all">{t('flow.filter.all')}</option>
          <option value="any">{t('flow.filter.any')}</option>
        </NativeSelect>
      )}
      <ul className="flex flex-col gap-2">
        {conditions.map((condition, at) => {
          const { column = '', op = '=', values = [], expression } = condition;
          const n = at + 1;
          return (
            <Row
              key={at}
              label={t('flow.filter.remove', { n })}
              onRemove={() => onChange({ conditions: without(conditions, at) })}
            >
              {expression !== undefined ? (
                <Input
                  aria-label={t('flow.filter.expression', { n })}
                  className="font-mono"
                  value={expression}
                  onChange={(event) => set(at, { expression: event.target.value })}
                />
              ) : (
                <>
                  <ColumnInput
                    label={t('flow.filter.column', { n })}
                    value={column}
                    known={before}
                    onChange={(name) =>
                      set(at, {
                        column: name,
                        values: values.map(({ text }) => valueOf(text, typeOf(name))),
                      })
                    }
                  />
                  <NativeSelect
                    aria-label={t('flow.filter.op', { n })}
                    className="w-full"
                    value={op}
                    onChange={(event) => {
                      const next = event.target.value;
                      const texts =
                        isList(next) && isList(op)
                          ? values.map(({ text }) => text)
                          : Array.from({ length: valuesOf(next) }, (_, i) => values[i]?.text ?? '');
                      set(at, {
                        op: next,
                        values: texts.flatMap((text) => valuesFrom(next, text, typeOf(column))),
                      });
                    }}
                  >
                    {OPS.map((one) => (
                      <option key={one} value={one}>
                        {t(`flow.ops.${one}`)}
                      </option>
                    ))}
                  </NativeSelect>
                  {isList(op) ? (
                    <ListInput
                      label={t('flow.filter.list', { n })}
                      value={values.map(({ text }) => text).join(', ')}
                      onChange={(text) => set(at, { values: valuesFrom(op, text, typeOf(column)) })}
                    />
                  ) : (
                    Array.from({ length: valuesOf(op) }, (_, i) => (
                      <Input
                        key={i}
                        aria-label={t(i === 0 ? 'flow.filter.value' : 'flow.filter.until', { n })}
                        value={values[i]?.text ?? ''}
                        onChange={(event) => {
                          const [value] = valuesFrom(op, event.target.value, typeOf(column));
                          const next = Array.from(
                            { length: valuesOf(op) },
                            (_, j) => values[j] ?? valueOf('', ''),
                          );
                          next[i] = value;
                          set(at, { values: next });
                        }}
                      />
                    ))
                  )}
                </>
              )}
            </Row>
          );
        })}
      </ul>
      <div className="flex flex-wrap gap-2">
        <AddRow
          onClick={() =>
            onChange({
              conditions: [...conditions, { column: '', op: '=', values: [valueOf('', '')] }],
            })
          }
        >
          {t('flow.filter.add')}
        </AddRow>
        <AddRow onClick={() => onChange({ conditions: [...conditions, { expression: '' }] })}>
          {t('flow.filter.addExpression')}
        </AddRow>
      </div>
    </div>
  );
}

/** Values with commas between them. What is typed stays as it is until the person leaves the field. */
function ListInput({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (text: string) => void;
}) {
  return (
    <Input
      key={value}
      aria-label={label}
      defaultValue={value}
      onBlur={(event) => event.target.value !== value && onChange(event.target.value)}
    />
  );
}

type Column = NonNullable<Block['columns']>[number];

function ColumnRows({
  columns,
  known,
  taken,
  onChange,
}: {
  columns: Column[];
  known: Known[] | null;
  /** The names that are on the other side of a join. */
  taken: string[];
  onChange: (columns: Column[]) => void;
}) {
  const { t } = useTranslation('transforms');
  const free = (name: string) => {
    const used = [...taken, ...columns.map(({ as }) => as)].map((one) => one.toLowerCase());
    let as = name;
    for (let n = 2; as !== '' && used.includes(as.toLowerCase()); n += 1) as = `${name}_${n}`;
    return as;
  };
  const rest = (known ?? []).filter(({ name }) => !columns.some((column) => column.name === name));
  return (
    <div className="flex flex-col gap-3">
      <ul className="flex flex-col gap-2">
        {columns.map(({ name, as }, at) => (
          <Row
            key={at}
            label={t('flow.columns.remove', { column: as || name })}
            onRemove={() => onChange(without(columns, at))}
          >
            <ColumnInput
              label={t('flow.columns.column', { n: at + 1 })}
              value={name}
              known={known}
              onChange={(next) =>
                onChange(changed(columns, at, { name: next, ...(as === name ? { as: next } : {}) }))
              }
            />
            <Input
              aria-label={t('flow.columns.as', { n: at + 1 })}
              maxLength={63}
              value={as}
              onChange={(event) => onChange(changed(columns, at, { as: event.target.value }))}
            />
          </Row>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <AddRow
          onClick={() => {
            const name = rest[0]?.name ?? '';
            onChange([...columns, { name, as: free(name) }]);
          }}
        >
          {t('flow.columns.add')}
        </AddRow>
        {rest.length > 1 && (
          <AddRow
            onClick={() =>
              onChange([
                ...columns,
                ...rest
                  .slice(0, 100 - columns.length)
                  .map(({ name }) => ({ name, as: free(name) })),
              ])
            }
          >
            {t('flow.columns.addAll', { count: rest.length })}
          </AddRow>
        )}
      </div>
    </div>
  );
}

function CalculateFields({ block, onChange }: FieldsProps) {
  const { t } = useTranslation('transforms');
  const all = block.calculations ?? [];
  const set = (calculations: typeof all) => onChange({ calculations });
  return (
    <div className="flex flex-col gap-3">
      <ul className="flex flex-col gap-2">
        {all.map(({ as, expression }, at) => (
          <Row
            key={at}
            label={t('flow.calculate.remove', { n: at + 1 })}
            onRemove={() => set(without(all, at))}
          >
            <Input
              aria-label={t('flow.calculate.as', { n: at + 1 })}
              placeholder={t('flow.calculate.name')}
              maxLength={63}
              value={as}
              onChange={(event) => set(changed(all, at, { as: event.target.value }))}
            />
            <Input
              aria-label={t('flow.calculate.expression', { n: at + 1 })}
              placeholder="total - coalesce(fee, 0)"
              className="font-mono"
              value={expression}
              onChange={(event) => set(changed(all, at, { expression: event.target.value }))}
            />
          </Row>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('flow.calculate.hint')}</p>
      <AddRow onClick={() => set([...all, { as: '', expression: '' }])}>
        {t('flow.calculate.add')}
      </AddRow>
    </div>
  );
}

function JoinFields({ block, before, beside, onChange }: FieldsProps) {
  const { t } = useTranslation('transforms');
  const id = useId();
  const on = block.on ?? [];
  return (
    <div className="flex flex-col gap-4">
      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1.5 text-sm font-medium">{t('flow.join.which')}</legend>
        {(['left', 'inner'] as const).map((kind) => (
          <label key={kind} className="flex items-center gap-2 text-sm">
            <input
              type="radio"
              name={id}
              checked={(block.join ?? 'left') === kind}
              onChange={() => onChange({ join: kind })}
            />
            {t(`flow.join.${kind}`)}
          </label>
        ))}
      </fieldset>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{t('flow.join.on')}</legend>
        <ul className="flex flex-col gap-2">
          {on.map(({ left, right }, at) => (
            <Row
              key={at}
              label={t('flow.join.remove', { n: at + 1 })}
              onRemove={() => onChange({ on: without(on, at) })}
            >
              <ColumnInput
                label={t('flow.join.leftColumn', { n: at + 1 })}
                value={left}
                known={before}
                onChange={(name) => onChange({ on: changed(on, at, { left: name }) })}
              />
              <ColumnInput
                label={t('flow.join.rightColumn', { n: at + 1 })}
                value={right}
                known={beside}
                onChange={(name) => onChange({ on: changed(on, at, { right: name }) })}
              />
            </Row>
          ))}
        </ul>
        <AddRow onClick={() => onChange({ on: [...on, { left: '', right: '' }] })}>
          {t('flow.join.add')}
        </AddRow>
      </fieldset>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{t('flow.join.brings')}</legend>
        <ColumnRows
          columns={block.columns ?? []}
          known={beside}
          taken={(before ?? []).map(({ name }) => name)}
          onChange={(columns) => onChange({ columns })}
        />
      </fieldset>
    </div>
  );
}

const nameOfBy = (column: string, unit?: string) => (unit && column ? `${column}_${unit}` : column);
const nameOfSummary = (how: string, column?: string) =>
  how === 'count' ? 'rows' : column ? `${column}_${how}` : '';

function GroupFields({ block, before, onChange }: FieldsProps) {
  const { t } = useTranslation('transforms');
  const by = block.by ?? [];
  const summaries = block.summaries ?? [];
  // A name that nobody chose follows what it is about.
  const setBy = (at: number, edited: Partial<(typeof by)[number]>) => {
    const one = by[at];
    const next = { ...one, ...edited };
    if (!('as' in edited) && one.as === nameOfBy(one.column, one.unit))
      next.as = nameOfBy(next.column, next.unit);
    onChange({ by: changed(by, at, next) });
  };
  const setSummary = (at: number, edited: Partial<(typeof summaries)[number]>) => {
    const one = summaries[at];
    const next = { ...one, ...edited };
    if (next.function === 'count') next.column = undefined;
    if (!('as' in edited) && one.as === nameOfSummary(one.function, one.column))
      next.as = nameOfSummary(next.function, next.column);
    onChange({ summaries: changed(summaries, at, next) });
  };
  const hasUnit = (name: string) => {
    const type = before?.find((column) => column.name === name)?.type;
    return !type || type === 'date' || type === 'datetime';
  };
  return (
    <div className="flex flex-col gap-4">
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{t('flow.group.by')}</legend>
        <ul className="flex flex-col gap-2">
          {by.map(({ column, unit, as }, at) => (
            <Row
              key={at}
              label={t('flow.group.removeBy', { n: at + 1 })}
              onRemove={() => onChange({ by: without(by, at) })}
            >
              <ColumnInput
                label={t('flow.group.column', { n: at + 1 })}
                value={column}
                known={before}
                onChange={(name) =>
                  setBy(at, { column: name, ...(hasUnit(name) ? {} : { unit: undefined }) })
                }
              />
              {(unit || hasUnit(column)) && (
                <NativeSelect
                  aria-label={t('flow.group.unit', { n: at + 1 })}
                  className="w-full"
                  value={unit ?? ''}
                  onChange={(event) => setBy(at, { unit: event.target.value || undefined })}
                >
                  <option value="">{t('flow.group.asIs')}</option>
                  {UNITS.map((one) => (
                    <option key={one} value={one}>
                      {t(`flow.units.${one}`)}
                    </option>
                  ))}
                </NativeSelect>
              )}
              <Input
                aria-label={t('flow.group.as', { n: at + 1 })}
                maxLength={63}
                value={as}
                onChange={(event) => setBy(at, { as: event.target.value })}
              />
            </Row>
          ))}
        </ul>
        <AddRow onClick={() => onChange({ by: [...by, { column: '', as: '' }] })}>
          {t('flow.group.addBy')}
        </AddRow>
      </fieldset>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{t('flow.group.summaries')}</legend>
        <ul className="flex flex-col gap-2">
          {summaries.map(({ function: how, column = '', as }, at) => (
            <Row
              key={at}
              label={t('flow.group.removeSummary', { n: at + 1 })}
              onRemove={() => onChange({ summaries: without(summaries, at) })}
            >
              <NativeSelect
                aria-label={t('flow.group.function', { n: at + 1 })}
                className="w-full"
                value={how}
                onChange={(event) => setSummary(at, { function: event.target.value })}
              >
                {SUMMARIES.map((one) => (
                  <option key={one} value={one}>
                    {t(`flow.functions.${one}`)}
                  </option>
                ))}
              </NativeSelect>
              {how !== 'count' && (
                <ColumnInput
                  label={t('flow.group.of', { n: at + 1 })}
                  value={column}
                  known={before}
                  onChange={(name) => setSummary(at, { column: name })}
                />
              )}
              <Input
                aria-label={t('flow.group.summaryAs', { n: at + 1 })}
                maxLength={63}
                value={as}
                onChange={(event) => setSummary(at, { as: event.target.value })}
              />
            </Row>
          ))}
        </ul>
        <AddRow
          onClick={() => onChange({ summaries: [...summaries, { function: 'count', as: 'rows' }] })}
        >
          {t('flow.group.addSummary')}
        </AddRow>
      </fieldset>
    </div>
  );
}

function SqlFields({ block, onChange }: FieldsProps) {
  const { t } = useTranslation('transforms');
  const id = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <textarea
        aria-label={t('flow.sql.label')}
        aria-describedby={id}
        rows={8}
        spellCheck={false}
        className={TEXT}
        value={block.sql ?? ''}
        onChange={(event) => onChange({ sql: event.target.value })}
      />
      <p id={id} className="text-xs text-muted-foreground">
        {t('flow.sql.hint')}
      </p>
    </div>
  );
}
