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
import { FilterFrame } from '@/shared/filters/FilterFrame';
import { type AskChoices, groupsOf, isActive } from '@/shared/filters/filters';
import { ScenarioSelect } from '@/shared/filters/ScenarioSelect';
import { useFilterForm } from '@/shared/filters/useFilterForm';
import type { Scenario } from '@/shared/layout/sources';
import { Button } from '@/shared/ui/button';
import { Sheet, SheetContent, SheetTitle } from '@/shared/ui/sheet';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef } from '../types';
import { FilterControl } from './FilterControl';

/** The controls are the ones of a computer, for a finger: 44px tall and as wide as they can be. */
const STACKED = cn(
  'flex flex-col gap-4',
  '[&_input:not([type=checkbox])]:h-11 [&_input:not([type=checkbox])]:w-full',
  '[&_input]:text-sm [&_select]:h-11 [&_select]:w-full [&_select]:text-sm',
  '[&_[role=group]>button]:flex-1 [&_[role=group]]:w-full [&_button]:min-h-11',
  '[&_.relative]:w-full',
);

interface Props {
  dashUlid: string;
  /** All the ones of the dashboard: some depend on others. */
  defs: DashboardFilterDef[];
  /** The ones to show, without those that a card has. */
  shown?: DashboardFilterDef[];
  /** The filters are applied with a button. */
  manual?: boolean;
  /** Behind a button instead of over the cards. */
  place?: 'side' | 'floating';
  scenarios?: Scenario[];
}

export function FilterBar({
  dashUlid,
  defs,
  shown = defs,
  manual = false,
  place,
  scenarios,
}: Props) {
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

  if (shown.length === 0 && !scenarios?.length) return null;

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

  const activeCount = shown.filter((def) => isActive(def, filterValues)).length;
  const groups = groupsOf(shown);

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

  const scenario = (
    <ScenarioSelect
      scenarios={scenarios}
      defs={defs}
      values={filterValues}
      onApply={setFilters}
      className="h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    />
  );

  const stack = (
    <>
      {scenario}
      {groups.map((group) => (
        <div
          key={group.name}
          className="flex flex-col gap-4"
          {...(group.name ? { role: 'group', 'aria-label': group.name } : {})}
        >
          {group.name && <h3 className="text-sm font-semibold">{group.name}</h3>}
          {group.defs.map((def) => (
            <div key={def.key} className="flex flex-col gap-1.5">
              <span className="text-xs font-medium text-muted-foreground">{def.label}</span>
              {renderDef(def)}
            </div>
          ))}
        </div>
      ))}
    </>
  );

  if (place) {
    return (
      <FilterFrame place={place} active={activeCount}>
        <div className={STACKED}>{stack}</div>
        {manual && applyAll}
        {dirty && (
          <Button variant="outline" onClick={clearAll}>
            <X className="h-4 w-4" />
            {t('filterbar.clear')}
          </Button>
        )}
      </FilterFrame>
    );
  }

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
            <span className="rounded-full bg-primary/15 px-2 py-0.5 text-xs font-semibold text-foreground">
              {t('mobile:filters.active', { count: activeCount })}
            </span>
          )}
        </button>

        <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
          <SheetContent side="bottom" className="gap-4 p-4" hideClose>
            <SheetTitle className="text-base font-semibold">{t('mobile:filters.title')}</SheetTitle>
            <div className={STACKED}>{stack}</div>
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
        {scenario}
        {groups.map((group, i) => (
          <Fragment key={group.name}>
            {i > 0 && <span className="h-5 w-px bg-border" aria-hidden="true" />}
            <div
              className="flex flex-wrap items-center gap-x-4 gap-y-2"
              {...(group.name ? { role: 'group', 'aria-label': group.name } : {})}
            >
              {group.name && <span className="text-xs font-semibold">{group.name}</span>}
              {group.defs.map((def) => (
                <div key={def.key} className="flex items-center gap-2">
                  <span className="text-xs font-medium text-muted-foreground">{def.label}</span>
                  {renderDef(def)}
                </div>
              ))}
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
