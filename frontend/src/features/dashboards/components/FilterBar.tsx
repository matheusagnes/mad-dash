// Dashboard filter bar. Defs come from effectiveFilterDefs (persisted global
// filters; M1 has no widget-param fallback yet — see lib/params.ts). Applying
// a value only re-renders the widgets it reaches: WidgetCell keys its render
// query on the resolved params, so untouched widgets keep their cache.
// Controls per type: select with ≤3 options becomes a segmented control, and with
// several choices a list of boxes;
// text/number apply on Enter (or the button); boolean applies immediately; both
// kinds of date use the one picker of the product. Options that come from the data
// depend on the values of other filters (shared/filters).
//
// Below the `sm` breakpoint the bar is a SHEET: five filters wrapped across
// four lines push the first card off a phone screen, so the bar collapses to
// one row summarising how many filters are active and opens a bottom sheet
// with the very same controls, stacked and thumb-sized.
import { Search, SlidersHorizontal, X } from 'lucide-react';
import { Fragment, useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { OrganizationPeriodPicker } from '@/features/settings/components/OrganizationPeriodPicker';
import { ApplyFilters, ChoiceSelect } from '@/shared/filters/ChoiceSelect';
import { type AskChoices, isSourced, namedOptions, valueIn } from '@/shared/filters/filters';
import { ManyChoice } from '@/shared/filters/ManyChoice';
import { useFilterForm } from '@/shared/filters/useFilterForm';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Sheet, SheetContent, SheetTitle } from '@/shared/ui/sheet';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef, DashboardFilterOption } from '../types';

interface Props {
  dashUlid: string;
  defs: DashboardFilterDef[];
  /** The filters are applied with a button. */
  manual?: boolean;
}

interface ControlProps {
  def: DashboardFilterDef;
  current: string;
  onApply: (value: string) => void;
}

function Segmented({
  def,
  current,
  onApply,
  options,
}: ControlProps & { options: DashboardFilterOption[] }) {
  return (
    <div
      role="group"
      aria-label={def.label}
      className="flex overflow-hidden rounded-md border text-xs"
    >
      {options.map((o) => (
        <button
          key={o.value === '' ? '__all' : o.value}
          type="button"
          aria-pressed={current === o.value}
          className={cn(
            'border-l px-2.5 py-1 font-medium transition-colors first:border-l-0',
            current === o.value
              ? 'bg-primary text-primary-foreground'
              : 'bg-card text-muted-foreground hover:bg-secondary hover:text-foreground',
          )}
          onClick={() => onApply(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

const SELECT =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** ≤3 options → segmented control, otherwise a native select (+ "All"). */
function SelectControl({
  def,
  current,
  onApply,
  options,
  none,
}: ControlProps & { options: DashboardFilterOption[]; none: string }) {
  if (options.length <= 3) {
    return (
      <Segmented
        def={def}
        current={current}
        onApply={onApply}
        options={[{ value: '', label: none }, ...options]}
      />
    );
  }
  return (
    <select
      aria-label={def.label}
      className={SELECT}
      value={current}
      onChange={(e) => onApply(e.target.value)}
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

export function FilterBar({ dashUlid, defs, manual = false }: Props) {
  const { t, i18n } = useTranslation('dash');
  const filterValues = useEditorStore((s) => s.filterValues);
  const setFilters = useEditorStore((s) => s.setFilters);
  const clearFilters = useEditorStore((s) => s.clearFilters);

  const ask = useCallback<AskChoices>(
    (key, asked) => dashboardsApi.choices(dashUlid, key, asked),
    [dashUlid],
  );
  const form = useFilterForm({ defs, values: filterValues, manual, ask, onApply: setFilters });

  // Local draft for typed inputs — only applied on Enter/button.
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [sheetOpen, setSheetOpen] = useState(false);

  if (defs.length === 0) return null;

  const valueOf = (def: DashboardFilterDef) => valueIn(form.values, def);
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

  const renderDef = (def: DashboardFilterDef) => {
    switch (def.type) {
      case 'select':
      case 'period': {
        const onApply = (value: string) => apply(def.key, value);
        if (isSourced(def)) {
          return (
            <ChoiceSelect
              def={def}
              values={form.values}
              ask={ask}
              onChange={onApply}
              selectClass={SELECT}
              inputClass={cn(SELECT, 'w-40')}
            />
          );
        }
        if (def.multiple) {
          return (
            <ManyChoice
              def={def}
              value={valueOf(def)}
              options={namedOptions(def, i18n)}
              onChange={onApply}
            />
          );
        }
        return (
          <SelectControl
            def={def}
            current={valueOf(def)}
            onApply={onApply}
            options={namedOptions(def, i18n)}
            none={t(def.type === 'period' ? 'filters:asSaved' : 'filterbar.all')}
          />
        );
      }
      case 'boolean':
        return (
          <Segmented
            def={def}
            current={valueOf(def)}
            onApply={(value) => apply(def.key, value)}
            options={[
              { value: '', label: t('filterbar.all') },
              { value: '1', label: t('filterbar.yes') },
              { value: '0', label: t('filterbar.no') },
            ]}
          />
        );
      case 'date':
      case 'date_range':
        return (
          <OrganizationPeriodPicker
            label={def.label}
            value={valueOf(def)}
            onChange={(value) => apply(def.key, value)}
            single={def.type === 'date'}
          />
        );
      default: {
        // text | number — draft locally, apply on Enter or the button.
        const value = draft[def.key] ?? valueOf(def);
        return (
          <div className="flex items-center gap-1">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-muted-foreground" />
              <Input
                type={def.type === 'number' ? 'number' : 'text'}
                aria-label={def.label}
                placeholder={def.label || t('filterbar.searchPlaceholder')}
                className="h-8 w-40 pl-7 text-xs"
                value={value}
                onChange={(e) => setDraft((d) => ({ ...d, [def.key]: e.target.value }))}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') apply(def.key, draft[def.key] ?? '');
                }}
              />
            </div>
            <button
              type="button"
              className="grid h-8 w-8 place-items-center rounded-md border text-muted-foreground hover:bg-secondary hover:text-foreground"
              title={t('filterbar.apply')}
              aria-label={t('filterbar.applyIn', { label: def.label })}
              onClick={() => apply(def.key, draft[def.key] ?? '')}
            >
              <Search className="h-3.5 w-3.5" />
            </button>
          </div>
        );
      }
    }
  };

  const clearAll = () => {
    setDraft({});
    form.undo();
    clearFilters();
  };

  const activeCount = defs.filter((def) => (filterValues[def.key] ?? '') !== '').length;

  const applyAll = (
    <ApplyFilters
      waiting={form.waiting}
      checking={form.checking}
      onApply={() => {
        form.apply();
        setSheetOpen(false);
      }}
      onUndo={form.undo}
    />
  );

  return (
    <>
      {/* Phone: one summary row + a bottom sheet. Rendered BEFORE the inline
          bar so the DOM order matches what is visible at each width. */}
      <div className="mb-3 sm:hidden">
        <button
          type="button"
          className="flex min-h-11 w-full items-center gap-2 rounded-lg border bg-card px-3 text-sm font-medium shadow-sm"
          aria-haspopup="dialog"
          aria-expanded={sheetOpen}
          onClick={() => setSheetOpen(true)}
        >
          <SlidersHorizontal className="h-4 w-4 shrink-0 text-muted-foreground" />
          <span className="flex-1 text-left">{t('mobile:filters.open')}</span>
          {activeCount > 0 && (
            <span className="rounded-full bg-primary/15 px-2 py-0.5 text-xs font-semibold text-primary">
              {t('mobile:filters.active', { count: activeCount })}
            </span>
          )}
        </button>

        <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
          <SheetContent side="bottom" className="gap-4 p-4" hideClose>
            <SheetTitle className="text-base font-semibold">{t('mobile:filters.title')}</SheetTitle>
            {/* The controls are the desktop ones, re-sized for a finger:
                44px tall and full width instead of the 32px inline chips. */}
            <div
              className={cn(
                'flex flex-col gap-4',
                '[&_input]:h-11 [&_input]:w-full [&_input]:text-sm',
                '[&_select]:h-11 [&_select]:w-full [&_select]:text-sm',
                '[&_[role=group]>button]:flex-1 [&_[role=group]]:w-full [&_button]:min-h-11',
                '[&_.relative]:w-full',
              )}
            >
              {defs.map((def) => (
                <div key={def.key} className="flex flex-col gap-1.5">
                  <span className="text-xs font-medium text-muted-foreground">{def.label}</span>
                  {renderDef(def)}
                </div>
              ))}
            </div>
            {manual && applyAll}
            <div className="flex gap-2 pt-1">
              {dirty && (
                <Button variant="outline" className="min-h-11 flex-1" onClick={clearAll}>
                  <X className="h-4 w-4" />
                  {t('filterbar.clear')}
                </Button>
              )}
              <Button className="min-h-11 flex-1" onClick={() => setSheetOpen(false)}>
                {t('mobile:filters.done')}
              </Button>
            </div>
          </SheetContent>
        </Sheet>
      </div>

      {/* Tablet and up: the controls inline, as authored. */}
      <div className="mb-3 hidden flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border bg-card px-3 py-2 shadow-sm sm:flex">
        {defs.map((def, i) => (
          <Fragment key={def.key}>
            {i > 0 && <span className="hidden h-5 w-px bg-border sm:block" aria-hidden="true" />}
            <div className="flex items-center gap-2">
              <span className="text-xs font-medium text-muted-foreground">{def.label}</span>
              {renderDef(def)}
            </div>
          </Fragment>
        ))}
        <span className="flex-1" />
        {manual && applyAll}
        {dirty && (
          <button
            type="button"
            className="flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground"
            onClick={clearAll}
          >
            <X className="h-3 w-3" />
            {t('filterbar.clear')}
          </button>
        )}
      </div>
    </>
  );
}
