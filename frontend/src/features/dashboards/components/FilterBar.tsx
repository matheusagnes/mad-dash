// Dashboard filter bar. Defs come from effectiveFilterDefs (persisted global
// filters; M1 has no widget-param fallback yet — see lib/params.ts). Applying
// a value only re-renders the widgets it reaches: WidgetCell keys its render
// query on the resolved params, so untouched widgets keep their cache.
// Controls per type: select with ≤3 options becomes a segmented control;
// text/number apply on Enter (or the button); date/boolean apply immediately;
// date_range is two date inputs serialized as "from..to". Selects without
// static options resolve them from their dataset field source
// (GET /datasets/{ulid}/field-values).
//
// Below the `sm` breakpoint the bar is a SHEET: five filters wrapped across
// four lines push the first card off a phone screen, so the bar collapses to
// one row summarising how many filters are active and opens a bottom sheet
// with the very same controls, stacked and thumb-sized.
import { Search, SlidersHorizontal, X } from 'lucide-react';
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { useDatasetFieldValues } from '@/features/datasets/queries';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Sheet, SheetContent, SheetTitle } from '@/shared/ui/sheet';
import { useEditorStore } from '../editor-store';
import { defaultValueOf } from '../lib/params';
import type { DashboardFilterDef, DashboardFilterOption } from '../types';

interface Props {
  defs: DashboardFilterDef[];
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

/** ≤3 options → segmented control, otherwise a native select (+ "All"). */
function SelectControl({
  def,
  current,
  onApply,
  options,
}: ControlProps & { options: DashboardFilterOption[] }) {
  const { t } = useTranslation('dash');
  if (options.length <= 3) {
    return (
      <Segmented
        def={def}
        current={current}
        onApply={onApply}
        options={[{ value: '', label: t('filterbar.all') }, ...options]}
      />
    );
  }
  return (
    <select
      aria-label={def.label}
      className="h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      value={current}
      onChange={(e) => onApply(e.target.value)}
    >
      <option value="">{t('filterbar.all')}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

/** Select whose options come from a dataset field (distinct values). */
function SourcedSelectControl({ def, current, onApply }: ControlProps) {
  const source = def.optionsSource;
  const query = useDatasetFieldValues(
    source?.dataset ?? null,
    source?.field ?? null,
    source?.limit,
  );
  const options: DashboardFilterOption[] = (query.data?.values ?? [])
    .filter((v): v is string | number | boolean => v !== null)
    .map((v) => ({ value: String(v), label: String(v) }));
  return <SelectControl def={def} current={current} onApply={onApply} options={options} />;
}

export function FilterBar({ defs }: Props) {
  const { t } = useTranslation('dash');
  const filterValues = useEditorStore((s) => s.filterValues);
  const setFilter = useEditorStore((s) => s.setFilter);
  const clearFilters = useEditorStore((s) => s.clearFilters);

  // Local draft for typed inputs — only applied on Enter/button.
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [sheetOpen, setSheetOpen] = useState(false);

  if (defs.length === 0) return null;

  const valueOf = (def: DashboardFilterDef) => filterValues[def.key] ?? defaultValueOf(def);
  const dirty = Object.keys(filterValues).length > 0;

  const apply = (key: string, value: string) => {
    setDraft((d) => {
      if (!(key in d)) return d;
      const rest = { ...d };
      delete rest[key];
      return rest;
    });
    setFilter(key, value);
  };

  const renderDef = (def: DashboardFilterDef) => {
    switch (def.type) {
      case 'select': {
        const onApply = (value: string) => apply(def.key, value);
        if ((def.options?.length ?? 0) === 0 && def.optionsSource) {
          return <SourcedSelectControl def={def} current={valueOf(def)} onApply={onApply} />;
        }
        return (
          <SelectControl
            def={def}
            current={valueOf(def)}
            onApply={onApply}
            options={def.options ?? []}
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
        return (
          <Input
            type="date"
            aria-label={def.label}
            className="h-8 w-auto text-xs"
            value={valueOf(def)}
            onChange={(e) => apply(def.key, e.target.value)}
          />
        );
      case 'date_range': {
        // Serialized as "from..to"; either side may be empty.
        const [from = '', to = ''] = valueOf(def).split('..');
        return (
          <div className="flex items-center gap-1">
            <Input
              type="date"
              aria-label={`${def.label} — ${t('filterbar.from')}`}
              className="h-8 w-auto text-xs"
              value={from}
              onChange={(e) => apply(def.key, `${e.target.value}..${to}`)}
            />
            <span className="text-xs text-muted-foreground">–</span>
            <Input
              type="date"
              aria-label={`${def.label} — ${t('filterbar.to')}`}
              className="h-8 w-auto text-xs"
              value={to}
              onChange={(e) => apply(def.key, `${from}..${e.target.value}`)}
            />
          </div>
        );
      }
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
    clearFilters();
  };

  const activeCount = defs.filter((def) => (filterValues[def.key] ?? '') !== '').length;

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
