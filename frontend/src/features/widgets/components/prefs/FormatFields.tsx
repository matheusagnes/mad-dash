/** How a number or a date is written. The server puts it on the block, and never writes one. */
import { useTranslation } from 'react-i18next';
import type { DateStyle, TimeUnit } from '@/shared/blocks/types';
import { CURRENCIES, TIME_UNITS } from '@/features/datasets/types';
import { useBuilderStore } from '../../builder-store';
import type { ShownColumn } from '../../lib/shown-columns';
import type { FormatDescriptor } from '../../types';
import { ChoiceField, NumberField, Section, SwitchField, TextField } from './fields';

const DATE_STYLES: DateStyle[] = [
  'short',
  'medium',
  'long',
  'weekday',
  'day_month',
  'month',
  'month_long',
  'quarter',
  'year',
];
type Kind = FormatDescriptor['kind'];
/** A text is written as it is, whatever opens or draws it. */
const TEXTS: Array<Kind | undefined> = ['url', 'email', 'image'];

export function FormatFields({
  label,
  format,
  onChange,
  kinds = ['number', 'currency', 'percent', 'duration', 'date'],
}: {
  label: string;
  format: FormatDescriptor | undefined;
  onChange: (format: FormatDescriptor | undefined) => void;
  kinds?: Kind[];
}) {
  const { t } = useTranslation('builder');
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const patch = (change: Partial<FormatDescriptor>) => {
    const next = { ...format, kind: format?.kind ?? kinds[0], ...change } as FormatDescriptor;
    for (const key of Object.keys(next) as Array<keyof FormatDescriptor>) {
      if (next[key] === undefined) delete next[key];
    }
    onChange(next);
  };
  const choose = (kind: Kind | 'none') => {
    if (kind === 'none') return onChange(undefined);
    // What is about another kind of value would be refused, or read as something else.
    const { decimals, compact, prefix, suffix, scale } = format ?? {};
    const same =
      kind === 'date' || TEXTS.includes(kind) ? {} : { decimals, compact, prefix, suffix, scale };
    onChange(
      JSON.parse(
        JSON.stringify({
          ...same,
          kind,
          ...(kind === 'currency' ? { currency: CURRENCIES[0] } : {}),
          ...(kind === 'duration' ? { unit: 'seconds' } : {}),
          ...(kind === 'date' ? { date: 'short' } : {}),
        }),
      ) as FormatDescriptor,
    );
  };

  return (
    <div className="flex flex-col gap-3">
      <ChoiceField<Kind | 'none'>
        label={label}
        value={format?.kind ?? 'none'}
        onChange={choose}
        options={[
          { value: 'none' as const, label: t('prefs.formatNone') },
          ...kinds.map((kind) => ({ value: kind, label: t(`format.kinds.${kind}`) })),
        ]}
      />
      {format?.kind === 'date' && (
        <ChoiceField<DateStyle>
          label={t('format.dateStyle')}
          value={format.date ?? 'short'}
          onChange={(date) => patch({ date })}
          options={DATE_STYLES.map((value) => ({ value, label: t(`format.dates.${value}`) }))}
        />
      )}
      {format?.kind === 'image' && (
        <p className="text-xs text-muted-foreground">{t('format.imageHint')}</p>
      )}
      {format && format.kind !== 'date' && !TEXTS.includes(format.kind) && (
        <>
          <div className="grid grid-cols-2 gap-2">
            {format.kind === 'currency' && (
              <ChoiceField<string>
                label={t('format.currency')}
                value={format.currency ?? CURRENCIES[0]}
                onChange={(currency) => patch({ currency })}
                options={CURRENCIES.map((value) => ({ value, label: value }))}
              />
            )}
            {format.kind === 'duration' && (
              <ChoiceField<TimeUnit>
                label={t('format.unit')}
                value={format.unit ?? 'seconds'}
                onChange={(unit) => patch({ unit })}
                options={TIME_UNITS.map((value) => ({ value, label: t(`format.units.${value}`) }))}
              />
            )}
            {format.kind !== 'duration' && (
              <NumberField
                label={t('prefs.decimals')}
                min={0}
                max={6}
                step={1}
                value={format.decimals}
                onChange={(decimals) => patch({ decimals })}
                onBlur={endCoalesce}
              />
            )}
            <TextField
              label={t('format.prefix')}
              maxLength={12}
              value={format.prefix}
              onChange={(prefix) => patch({ prefix })}
              onBlur={endCoalesce}
            />
            <TextField
              label={t('format.suffix')}
              maxLength={12}
              value={format.suffix}
              onChange={(suffix) => patch({ suffix })}
              onBlur={endCoalesce}
            />
          </div>
          {format.kind !== 'duration' && (
            <NumberField
              label={t('format.scale')}
              hint={t('format.scaleHint')}
              value={format.scale}
              // Zero would erase every number, and is only a step while somebody types 0.01.
              onChange={(scale) => patch({ scale: scale || undefined })}
              onBlur={endCoalesce}
              placeholder="1"
            />
          )}
        </>
      )}
      {format?.kind !== 'date' && format?.kind !== 'duration' && kinds[0] !== 'url' && (
        <SwitchField
          label={t('prefs.compact')}
          hint={t('prefs.compactHint')}
          value={format?.compact === true}
          onChange={(on) => patch({ compact: on || undefined })}
        />
      )}
    </div>
  );
}

function kindsOf({ isDate, isNumber }: ShownColumn): Kind[] {
  if (isDate) return ['date'];
  return isNumber ? ['number', 'currency', 'percent', 'duration'] : ['url', 'email', 'image'];
}

/** One format for each column, for the charts and tables that show more than one. */
export function ColumnFormats({
  columns,
  /** One column alone has the format of the widget. */
  least = 2,
  withTexts = false,
}: {
  columns: ShownColumn[];
  least?: number;
  /** A cell with a text may be a link or a picture. */
  withTexts?: boolean;
}) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const formats = useBuilderStore((s) => s.draft.display.style.formats) ?? {};
  const chosen = columns.filter((column) => withTexts || column.isNumber || column.isDate);
  if (chosen.length < least) return null;

  const set = (name: string, format: FormatDescriptor | undefined) => {
    const next = { ...formats };
    if (format) next[name] = format;
    else delete next[name];
    patchStyle({ formats: Object.keys(next).length ? next : undefined }, `formats.${name}`);
  };
  return (
    <Section title={t('format.byColumn')} isUsed={Object.keys(formats).length > 0}>
      {chosen.map((column) => (
        <FormatFields
          key={column.name}
          label={column.label}
          format={formats[column.name]}
          onChange={(format) => set(column.name, format)}
          kinds={kindsOf(column)}
        />
      ))}
    </Section>
  );
}
