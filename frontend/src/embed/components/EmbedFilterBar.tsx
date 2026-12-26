// Embed filter bar — pure-CSS mirror of the studio FilterBar semantics
// (Tailwind and shared/ui are studio-only): select with ≤3 options renders a
// segmented control, larger selects a native <select>, text/number apply on
// Enter (or the button), date/boolean apply immediately, both kinds of date
// use the one picker that the three bundles share. Filter defs flagged `locked` (pinned by
// the embed token) render as READ-ONLY chips — no control, value fixed.
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ApplyFilters, ChoiceSelect } from '@/shared/filters/ChoiceSelect';
import { ManyChoice } from '@/shared/filters/ManyChoice';
import { isSourced, namedOptions, sayFilter, valueIn } from '@/shared/filters/filters';
import { useFilterForm } from '@/shared/filters/useFilterForm';
import { todayIn } from '@/shared/period/period';
import { PeriodPicker } from '@/shared/period/PeriodPicker';
import { useEmbedStore } from '../store';
import type { EmbedFilterDef, EmbedFilterOption } from '../types';
import { EIcon } from './icons';

export function EmbedFilterBar({
  defs,
  zone,
  manual = false,
}: {
  defs: EmbedFilterDef[];
  zone: string | null | undefined;
  /** The filters are applied with a button. */
  manual?: boolean;
}) {
  const { t, i18n } = useTranslation('embed');
  const filterValues = useEmbedStore((s) => s.filterValues);
  const applyFilters = useEmbedStore((s) => s.applyFilters);
  const choices = useEmbedStore((s) => s.choices);
  const clearFilters = useEmbedStore((s) => s.clearFilters);

  const form = useFilterForm({
    defs,
    values: filterValues,
    manual,
    ask: choices,
    onApply: applyFilters,
  });

  // Local draft for typed inputs — only applied on Enter/button.
  const [draft, setDraft] = useState<Record<string, string>>({});

  // Phone widths turn the bar into a DRAWER: a filter row that wraps onto
  // four lines pushes the first card below the fold, which is exactly what a
  // dashboard opened from a chat link must not do. Above the breakpoint the
  // toggle is hidden and the bar is always open (CSS only — see embed.css).
  const [open, setOpen] = useState(false);

  if (defs.length === 0) return null;

  const valueOf = (def: EmbedFilterDef) => valueIn(form.values, def);
  const dirty = Object.keys(form.values).length > 0;

  const apply = (key: string, value: string) => {
    setDraft((d) => {
      if (!(key in d)) return d;
      const rest = { ...d };
      delete rest[key];
      return rest;
    });
    form.change(key, value);
  };

  const clear = () => {
    setDraft({});
    form.undo();
    clearFilters();
  };

  const segmented = (def: EmbedFilterDef, options: EmbedFilterOption[]) => (
    <span role="group" aria-label={def.label} className="efb-seg">
      {options.map((o) => (
        <button
          key={o.value === '' ? '__all' : o.value}
          type="button"
          aria-pressed={valueOf(def) === o.value}
          className={valueOf(def) === o.value ? 'efb-seg-btn on' : 'efb-seg-btn'}
          onClick={() => apply(def.key, o.value)}
        >
          {o.label}
        </button>
      ))}
    </span>
  );

  const lockedChip = (def: EmbedFilterDef) => {
    const label = sayFilter(def, valueOf(def), i18n, todayIn(zone));
    return (
      <span className="efb-chip" title={t('filter.locked')}>
        <EIcon name="lock" size={11} />
        <span className="efb-chip-k">{def.label}</span>
        <span className="efb-chip-v">{label}</span>
      </span>
    );
  };

  const control = (def: EmbedFilterDef) => {
    switch (def.type) {
      case 'select':
      case 'period': {
        if (isSourced(def)) {
          return (
            <ChoiceSelect
              def={def}
              values={form.values}
              ask={choices}
              onChange={(value) => apply(def.key, value)}
              selectClass="efb-select"
              inputClass="efb-input efb-text"
            />
          );
        }
        const options = namedOptions(def, i18n);
        if (def.multiple) {
          return (
            <ManyChoice
              def={def}
              value={valueOf(def)}
              options={options}
              onChange={(value) => apply(def.key, value)}
            />
          );
        }
        const none = t(def.type === 'period' ? 'filters:asSaved' : 'filter.all');
        if (options.length <= 3) {
          return segmented(def, [{ value: '', label: none }, ...options]);
        }
        return (
          <select
            aria-label={def.label}
            className="efb-select"
            value={valueOf(def)}
            onChange={(e) => apply(def.key, e.target.value)}
          >
            <option value="">{none}</option>
            {options.map((o) => (
              <option key={o.value} value={o.value}>
                {o.label}
              </option>
            ))}
          </select>
        );
      }
      case 'boolean':
        return segmented(def, [
          { value: '', label: t('filter.all') },
          { value: '1', label: t('filter.yes') },
          { value: '0', label: t('filter.no') },
        ]);
      case 'date':
      case 'date_range':
        return (
          <PeriodPicker
            label={def.label}
            value={valueOf(def)}
            onChange={(value) => apply(def.key, value)}
            zone={zone}
            single={def.type === 'date'}
          />
        );
      default: {
        // text | number — draft locally, apply on Enter or the button.
        const value = draft[def.key] ?? valueOf(def);
        return (
          <span className="efb-search">
            <input
              type={def.type === 'number' ? 'number' : 'text'}
              aria-label={def.label}
              placeholder={def.label}
              className="efb-input efb-text"
              value={value}
              onChange={(e) => setDraft((d) => ({ ...d, [def.key]: e.target.value }))}
              onKeyDown={(e) => {
                if (e.key === 'Enter') apply(def.key, draft[def.key] ?? '');
              }}
            />
            <button
              type="button"
              className="efb-apply"
              title={t('filter.apply')}
              aria-label={`${t('filter.apply')} — ${def.label}`}
              onClick={() => apply(def.key, draft[def.key] ?? '')}
            >
              <EIcon name="search" size={12} />
            </button>
          </span>
        );
      }
    }
  };

  const activeCount = defs.filter((def) => (filterValues[def.key] ?? '') !== '').length;

  return (
    <div className={open ? 'efb-wrap efb-wrap-open' : 'efb-wrap'}>
      <button
        type="button"
        className="efb-toggle"
        aria-expanded={open}
        aria-controls="md-filters"
        onClick={() => setOpen((value) => !value)}
      >
        <EIcon name="filter" size={13} />
        <span className="efb-toggle-lbl">{t('filter.title')}</span>
        {activeCount > 0 && (
          <span className="efb-count">{t('filter.active', { count: activeCount })}</span>
        )}
        <span className="efb-toggle-chev" aria-hidden="true">
          <EIcon name="chevron" size={14} />
        </span>
      </button>
      <div className="efb" id="md-filters">
        {defs.map((def, i) => (
          <Fragment key={def.key}>
            {i > 0 && <span className="efb-sep" aria-hidden="true" />}
            {def.locked ? (
              lockedChip(def)
            ) : (
              <span className="efb-item">
                <span className="efb-lbl">{def.label}</span>
                {control(def)}
              </span>
            )}
          </Fragment>
        ))}
        <span className="efb-spring" />
        {manual && (
          <ApplyFilters
            waiting={form.waiting}
            checking={form.checking}
            onApply={form.apply}
            onUndo={form.undo}
          />
        )}
        {dirty && (
          <button type="button" className="efb-clear" onClick={clear}>
            <EIcon name="close" size={11} />
            {t('filter.clear')}
          </button>
        )}
      </div>
    </div>
  );
}
