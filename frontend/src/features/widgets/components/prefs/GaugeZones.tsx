/** The bands of a gauge: bad up to a limit, then a warning up to another one, and good after it. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useBuilderStore } from '../../builder-store';
import { canBorrow } from '../../lib/lenders';
import type { ShownColumn } from '../../lib/shown-columns';
import type { Limit, Zone } from '../../types';
import { CardPicker } from './CardPicker';
import { ChoiceField, NumberField } from './fields';

const NONE = '__none';
const FIXED = '__fixed';
const SHARE = '__share';
const CARD = '__card';

const sourceOf = ({ share, col, card }: Limit) =>
  card !== undefined ? CARD : share !== undefined ? SHARE : (col ?? FIXED);

export function GaugeZones({ columns }: { columns: ShownColumn[] }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const zones = useBuilderStore((s) => s.draft.display.style.zones) ?? [];
  const bad = zones.find(({ tone }) => tone === 'neg');
  const warning = zones.find(({ tone }) => tone === 'warn');

  const save = (tone: 'neg' | 'warn', limit: Limit | undefined) => {
    const next = [
      tone === 'neg' ? limit && { ...limit, tone } : bad,
      tone === 'warn' ? limit && { ...limit, tone } : warning,
    ].filter((zone): zone is Zone => zone !== undefined);
    // The last one goes to the end of the gauge, wherever that comes from.
    patchStyle(
      { zones: next.length ? [...next, { share: 1, tone: 'pos' }] : undefined },
      `zones.${tone}`,
    );
  };

  return (
    <>
      <LimitFields
        label={t('prefs.zoneWarn')}
        value={bad}
        columns={columns}
        onChange={(limit) => save('neg', limit)}
      />
      <LimitFields
        label={t('prefs.zoneGood')}
        value={warning}
        columns={columns}
        onChange={(limit) => save('warn', limit)}
      />
    </>
  );
}

function LimitFields({
  label,
  value,
  columns,
  onChange,
}: {
  label: string;
  value?: Limit;
  columns: ShownColumn[];
  onChange: (limit: Limit | undefined) => void;
}) {
  const { t } = useTranslation('builder');
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const hasRoom = useBuilderStore((s) => canBorrow(s.draft.display.style));
  const [isPicking, setPicking] = useState(false);
  const [isEmpty, setEmpty] = useState(false); // while somebody types another percentage
  const from = isPicking ? CARD : value ? sourceOf(value) : NONE;
  const numbers = columns.filter((column) => column.isNumber);

  return (
    <fieldset className="flex flex-col gap-3 rounded-md border border-border p-3">
      <legend className="sr-only">{label}</legend>
      <ChoiceField
        label={label}
        value={from}
        onChange={(next) => {
          setPicking(next === CARD);
          if (next === NONE) onChange(undefined);
          else if (next === FIXED) onChange({ upTo: 0 });
          else if (next === SHARE) onChange({ share: 0.7 });
          else if (next !== CARD) onChange({ col: next });
        }}
        options={[
          { value: NONE, label: t('prefs.zoneNone') },
          { value: FIXED, label: t('goals.fixed') },
          { value: SHARE, label: t('prefs.zoneShare') },
          ...(numbers.length > 1 || value?.col ? numbers : []).map(({ name, label: column }) => ({
            value: name,
            label: column,
          })),
          ...(from === CARD || hasRoom ? [{ value: CARD, label: t('goals.cardSource') }] : []),
        ]}
      />
      {from === FIXED && (
        <NumberField
          label={t('conditions.value')}
          value={value?.upTo}
          onChange={(upTo) => onChange({ upTo: upTo ?? 0 })}
          onBlur={endCoalesce}
        />
      )}
      {from === SHARE && (
        <NumberField
          label={t('prefs.zonePercent')}
          min={1}
          max={100}
          value={isEmpty ? undefined : Math.round((value?.share ?? 0) * 1000) / 10}
          onChange={(percent) => {
            setEmpty(percent === undefined);
            if (percent !== undefined)
              onChange({ share: Math.min(Math.max(percent, 1), 100) / 100 });
          }}
          onBlur={() => {
            setEmpty(false);
            endCoalesce();
          }}
        />
      )}
      {from === CARD && (
        <CardPicker
          value={value?.card}
          onChange={(card) => {
            setPicking(false);
            onChange({ card });
          }}
        />
      )}
    </fieldset>
  );
}
