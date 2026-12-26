// Dashboard filter bar. Defs come from effectiveFilterDefs (persisted global
// filters; M1 has no widget-param fallback yet — see lib/params.ts). Applying
// a value only re-renders the widgets it reaches: WidgetCell keys its render
// query on the resolved params, so untouched widgets keep their cache.
// The control of each type is in FilterControl.
//
// Below the `sm` breakpoint the bar is a SHEET: five filters wrapped across
// four lines push the first card off a phone screen, so the bar collapses to
// one row summarising how many filters are active and opens a bottom sheet
// with the very same controls, stacked and thumb-sized.
import { SlidersHorizontal, X } from 'lucide-react';
import { Fragment, useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { ApplyFilters } from '@/shared/filters/ChoiceSelect';
import type { AskChoices } from '@/shared/filters/filters';
import { useFilterForm } from '@/shared/filters/useFilterForm';
import { Button } from '@/shared/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/shared/ui/sheet';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef } from '../types';
import { FilterControl } from './FilterControl';

interface Props {
  dashUlid: string;
  defs: DashboardFilterDef[];
  /** The filters are applied with a button. */
  manual?: boolean;
}

export function FilterBar({ dashUlid, defs, manual = false }: Props) {
  const { t } = useTranslation('dash');
  const filterValues = useEditorStore((s) => s.filterValues);
  const setFilters = useEditorStore((s) => s.setFilters);
  const clearFilters = useEditorStore((s) => s.clearFilters);

  const ask = useCallback<AskChoices>(
    (key, asked) => dashboardsApi.choices(dashUlid, key, asked),
    [dashUlid],
  );
  const form = useFilterForm({ defs, values: filterValues, manual, ask, onApply: setFilters });

  /** Changes when everything is cleared, so that what was typed and not applied goes too. */
  const [round, setRound] = useState(0);
  const [sheetOpen, setSheetOpen] = useState(false);

  if (defs.length === 0) return null;

  const dirty = Object.keys(form.values).length > 0;
  const renderDef = (def: DashboardFilterDef) => (
    <FilterControl
      key={round}
      def={def}
      values={form.values}
      ask={ask}
      onChange={(value) => form.change(def.key, value)}
    />
  );

  const clearAll = () => {
    setRound(round + 1);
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
