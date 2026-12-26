/** The filters over the cards, and the ones that the author put inside of one. */
import { inBar, inCard } from '@/shared/filters/filters';
import { CardFilters, PlainFilterBar } from '@/shared/filters/PlainFilters';
import { useEmbedStore } from '../store';
import type { EmbedFilterDef, EmbedLayoutDoc } from '../types';

const NONE: EmbedFilterDef[] = [];

function useFilters() {
  return {
    defs: useEmbedStore((s) => s.dashboard?.filters) ?? NONE,
    zone: useEmbedStore((s) => s.dashboard?.timezone),
    values: useEmbedStore((s) => s.filterValues),
    ask: useEmbedStore((s) => s.choices),
    onApply: useEmbedStore((s) => s.applyFilters),
  };
}

export function EmbedFilterBar({ doc }: { doc: EmbedLayoutDoc }) {
  const filters = useFilters();
  const clear = useEmbedStore((s) => s.clearFilters);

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
export function EmbedCardFilters({ at }: { at: string }) {
  const filters = useFilters();
  return <CardFilters {...filters} shown={inCard(filters.defs, at)} />;
}
