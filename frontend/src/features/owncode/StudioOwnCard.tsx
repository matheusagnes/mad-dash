import { useMemo } from 'react';
import { useEditorStore } from '@/features/dashboards/editor-store';
import type { DashboardFilterDef, LayoutItem, TextItem } from '@/features/dashboards/types';
import { OwnCard } from '@/shared/own/OwnCard';
import { OwnCodeSign } from './OwnCodeSign';
import { useNamedCards } from './named-cards';

interface Props {
  item: TextItem;
  title: string;
  items: LayoutItem[];
  filterDefs: DashboardFilterDef[];
  dashUlid: string;
  editMode: boolean;
}

export function StudioOwnCard({ item, title, items, filterDefs, dashUlid, editMode }: Props) {
  const filters = useEditorStore((s) => s.filterValues);
  const setFilters = useEditorStore((s) => s.setFilters);
  const cards = useNamedCards(item.cards, items, filterDefs, filters, dashUlid, editMode);
  const { html, closed } = item;
  const shown = useMemo(() => ({ html, closed, title }), [html, closed, title]);
  return (
    <div className="flex h-full flex-col gap-1">
      <div className="min-h-0 flex-1" inert={editMode}>
        <OwnCard
          item={shown}
          cards={cards}
          filters={filters}
          onFilter={(key, value) => {
            if (filterDefs.some((def) => def.key === key)) setFilters({ [key]: value });
          }}
        />
      </div>
      {editMode && <OwnCodeSign code={html} className="px-3 pb-1" />}
    </div>
  );
}
