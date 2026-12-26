/** The columns of the draft, by the names that its style calls them by. */
import { useMemo } from 'react';
import { useBuilderStore } from '../builder-store';
import type { ResultColumn } from '../types';

export interface ShownColumn {
  name: string;
  label: string;
  isNumber: boolean;
  isDate: boolean;
}

export function useShownColumns(columns: ResultColumn[]): ShownColumn[] {
  const kind = useBuilderStore((s) => s.kind);
  const model = useBuilderStore((s) => s.draft.model);
  const pivot = useBuilderStore((s) => s.draft.pivot);
  return useMemo(() => {
    const labels = new Map(columns.map((c) => [c.name, c.label ?? c.name]));
    const isDate = new Map(
      columns.map((c) => [c.name, c.type === 'date' || c.type === 'datetime']),
    );
    const column = (name: string, isNumber: boolean): ShownColumn => ({
      name,
      label: labels.get(name) ?? name,
      isNumber,
      isDate: isDate.get(name) ?? false,
    });
    if (kind === 'sql') return columns.map((c) => column(c.name, c.type === 'number'));
    const { groups, numbers } =
      kind === 'model'
        ? {
            groups: model.dimensions.map((d) => d.field),
            numbers: [...model.metrics.map((m) => m.ref), ...model.calculations.map((c) => c.name)],
          }
        : {
            // A pivot has no colors for its headers.
            groups: [],
            numbers: [
              ...pivot.values.map((v) => v.metric),
              ...pivot.calculations.map((c) => c.name),
            ],
          };
    return [
      ...groups.map((name) => column(name, false)),
      ...numbers.map((name) => column(name, true)),
    ];
  }, [kind, model, pivot, columns]);
}
