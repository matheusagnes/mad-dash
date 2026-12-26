/** The filters over the cards, and the ones that the author put inside of one. */
import { inBar, inCard } from '@/shared/filters/filters';
import { CardFilters, PlainFilterBar } from '@/shared/filters/PlainFilters';
import { usePublicStore } from '../store';
import type { PublicFilterDef, PublicLayoutDoc } from '../types';

const NONE: PublicFilterDef[] = [];

function useFilters() {
  return {
    defs: usePublicStore((s) => s.dashboard?.filters) ?? NONE,
    zone: usePublicStore((s) => s.dashboard?.timezone),
    values: usePublicStore((s) => s.filterValues),
    ask: usePublicStore((s) => s.choices),
    onApply: usePublicStore((s) => s.applyFilters),
  };
}

export function PublicFilterBar({ doc }: { doc: PublicLayoutDoc }) {
  const filters = useFilters();
  const clear = usePublicStore((s) => s.clearFilters);

  return (
    <PlainFilterBar
      {...filters}
      shown={inBar(filters.defs, doc.items)}
      onClear={clear}
      manual={doc.manualFilters}
      place={doc.filterBar}
      scenarios={doc.scenarios}
    />
  );
}

/** The filters of a note, by its id, or of a widget. */
export function PublicCardFilters({ at }: { at: string }) {
  const filters = useFilters();
  return <CardFilters {...filters} shown={inCard(filters.defs, at)} />;
}
