/** The filters that the author put inside of a card or of a title. They apply at once. */
import { useCallback } from 'react';
import { type AskChoices, inCard } from '@/shared/filters/filters';
import { useFilterForm } from '@/shared/filters/useFilterForm';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef } from '../types';
import { FilterControl } from './FilterControl';

interface Props {
  dashUlid: string;
  defs: DashboardFilterDef[];
  /** A note by its id, or a widget. */
  at: string;
}

export function CardFilterControls({ dashUlid, defs, at }: Props) {
  const values = useEditorStore((s) => s.filterValues);
  const setFilters = useEditorStore((s) => s.setFilters);
  const ask = useCallback<AskChoices>(
    (key, asked) => dashboardsApi.choices(dashUlid, key, asked),
    [dashUlid],
  );
  const form = useFilterForm({ defs, values, manual: false, ask, onApply: setFilters });
  const shown = inCard(defs, at);
  if (shown.length === 0) return null;

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5 px-3 pb-1.5">
      {shown.map((def) => (
        <div key={def.key} className="flex min-w-0 items-center gap-2">
          <span className="text-xs font-medium text-muted-foreground">{def.label}</span>
          <FilterControl
            def={def}
            values={form.values}
            ask={ask}
            onChange={(value) => form.change(def.key, value)}
          />
        </div>
      ))}
    </div>
  );
}
