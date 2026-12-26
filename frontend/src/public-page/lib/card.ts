import { useMemo } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { type Answer, type Source, together } from '@/shared/layout/sources';
import { type CellState, usePublicStore } from '../store';

/** What came for some widgets, with the names that the dashboard gives them meanwhile. */
export function useAnswers(sources: Source[]): Answer[] {
  const cells = usePublicStore(useShallow((s) => sources.map(({ widget }) => s.cells[widget])));
  const widgets = usePublicStore((s) => s.dashboard?.widgets);
  return useMemo(
    () =>
      cells.map((cell, i) => ({
        ...cell,
        name: cell?.name ?? widgets?.find((one) => one.ulid === sources[i]?.widget)?.name,
      })),
    [cells, widgets, sources],
  );
}

const ALONE: Source[] = [];

/** What a card draws: its widget, with the others that go in the same chart. */
export function useCard(widget: string, others: Source[] = ALONE): CellState | undefined {
  const cell = usePublicStore((s) => s.cells[widget]);
  const answers = useAnswers(others);
  return useMemo(() => together(cell, answers), [cell, answers]);
}
