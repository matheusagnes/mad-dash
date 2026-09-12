// Embed filter bar — pure-CSS mirror of the studio FilterBar semantics
// (Tailwind and shared/ui are studio-only): select with ≤3 options renders a
// segmented control, larger selects a native <select>, text/number apply on
// Enter (or the button), date/boolean apply immediately, date_range is two
// date inputs serialized "from..to". Filter defs flagged `locked` (pinned by
// the embed token) render as READ-ONLY chips — no control, value fixed.
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useEmbedStore } from '../store';
import { defaultValueOf } from '../lib/params';
import type { EmbedFilterDef, EmbedFilterOption } from '../types';
import { EIcon } from './icons';

export function EmbedFilterBar({ defs }: { defs: EmbedFilterDef[] }) {
  const { t } = useTranslation('embed');
  const filterValues = useEmbedStore((s) => s.filterValues);
  const applyFilter = useEmbedStore((s) => s.applyFilter);
  const clearFilters = useEmbedStore((s) => s.clearFilters);

  // Local draft for typed inputs — only applied on Enter/button.
  const [draft, setDraft] = useState<Record<string, string>>({});

  // Phone widths turn the bar into a DRAWER: a filter row that wraps onto
  // four lines pushes the first card below the fold, which is exactly what a
  // dashboard opened from a chat link must not do. Above the breakpoint the
  // toggle is hidden and the bar is always open (CSS only — see embed.css).
  const [open, setOpen] = useState(false);

  if (defs.length === 0) return null;

  const valueOf = (def: EmbedFilterDef) => filterValues[def.key] ?? defaultValueOf(def);
  const dirty = Object.keys(filterValues).length > 0;

  const apply = (key: string, value: string) => {
    setDraft((d) => {
      if (!(key in d)) return d;
      const rest = { ...d };
      delete rest[key];
      return rest;
    });
    applyFilter(key, value);
  };

  const segmented = (def: EmbedFilterDef, options: EmbedFilterOption[]) => (
    <span role="group" aria-label={def.label} className="efb-seg">
      {options.map((o) => (
        <button
          key={o.value === '' ? '__all' : o.value}
          type="button"
          className={valueOf(def) === o.value ? 'efb-seg-btn on' : 'efb-seg-btn'}
          onClick={() => apply(def.key, o.value)}
        >
          {o.label}
        </button>
      ))}
    </span>
  );

  const lockedChip = (def: EmbedFilterDef) => {
    const value = valueOf(def);
    const label = def.fixedPerWidget
      ? t('filter.perWidget')
      : (def.options?.find((o) => o.value === value)?.label ??
        (value === '' ? t('filter.all') : value));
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
      case 'select': {
        const options = def.options ?? [];
        if (options.length <= 3) {
          return segmented(def, [{ value: '', label: t('filter.all') }, ...options]);
        }
        return (
          <select
            aria-label={def.label}
            className="efb-select"
            value={valueOf(def)}
            onChange={(e) => apply(def.key, e.target.value)}
          >
            <option value="">{t('filter.all')}</option>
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
        return (
          <input
            type="date"
            aria-label={def.label}
            className="efb-input"
            value={valueOf(def)}
            onChange={(e) => apply(def.key, e.target.value)}
          />
        );
      case 'date_range': {
        const [from = '', to = ''] = valueOf(def).split('..');
        return (
          <span className="efb-range">
            <input
              type="date"
              aria-label={`${def.label} — ${t('filter.from')}`}
              className="efb-input"
              value={from}
              onChange={(e) => apply(def.key, `${e.target.value}..${to}`)}
            />
            <span className="efb-dash">–</span>
            <input
              type="date"
              aria-label={`${def.label} — ${t('filter.to')}`}
              className="efb-input"
              value={to}
              onChange={(e) => apply(def.key, `${from}..${e.target.value}`)}
            />
          </span>
        );
      }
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
        {dirty && (
          <button type="button" className="efb-clear" onClick={clearFilters}>
            <EIcon name="close" size={11} />
            {t('filter.clear')}
          </button>
        )}
      </div>
    </div>
  );
}
