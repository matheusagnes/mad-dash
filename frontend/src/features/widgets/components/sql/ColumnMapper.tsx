/* eslint-disable react-hooks/refs -- dnd-kit's useDraggable API returns
 * setNodeRef/attributes/listeners meant to be spread during render; the
 * react-hooks v7 `refs` rule misreads that contract (same exemption the
 * config grants the ported shared/ dirs). */
/**
 * ColumnMapper — the SQL-kind mapping surface: result columns render as
 * chips that drag (or click) into the Dimension/Metric wells. One DndContext
 * covers source chips + wells + metric reordering. Every mapping change
 * re-runs suggestViz() while the type is unlocked.
 *
 * Ids inside the DndContext:
 *   col:<name>              draggable source chip
 *   well:dimension|metric   droppable well
 *   chip:<well>:<name>      chip inside a well (metric chips are sortable)
 */
import { useState } from 'react';
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useDraggable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core';
import { arrayMove } from '@dnd-kit/sortable';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { useBuilderStore } from '../../builder-store';
import { defaultWell, wellAccepts, type WellId } from '../../lib/field-compat';
import { groupsOf } from '../../lib/spec-map';
import { suggestViz } from '../../lib/suggest-viz';
import type { ResultColumn } from '../../types';
import { MappingWells } from '../wells/MappingWells';

function SourceChip({ column, mapped }: { column: ResultColumn; mapped: boolean }) {
  const drag = useDraggable({ id: `col:${column.name}` });
  const store = useBuilderStore();
  const { t } = useTranslation('browse');
  const type = t(`types.${column.type}`);

  return (
    <button
      type="button"
      ref={drag.setNodeRef}
      {...drag.attributes}
      {...drag.listeners}
      onClick={() => store.addColumn(defaultWell(column), column.name)}
      className={cn(
        'flex max-w-full cursor-grab items-center gap-1 rounded-full border border-border bg-muted/60 px-2.5 py-0.5 text-xs hover:border-primary/50',
        mapped && 'border-primary/40 bg-primary/10',
        drag.isDragging && 'opacity-40',
      )}
      title={type}
    >
      <span className="truncate">{column.label ?? column.name}</span>
      <span className="text-[10px] text-muted-foreground">{type}</span>
    </button>
  );
}

export function ColumnMapper({ columns }: { columns: ResultColumn[] }) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const mapping = useBuilderStore((s) => s.draft.mapping);
  const [active, setActive] = useState<ResultColumn | null>(null);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor),
  );

  /** Apply the viz suggestion after a mapping change (unlocked type only). */
  const suggestAfter = () => {
    // Read the FRESH mapping (the store commit already ran).
    const state = useBuilderStore.getState();
    const suggestion = suggestViz(state.draft.mapping, columns);
    if (suggestion) state.applySuggestion(suggestion);
  };

  const add = (well: WellId, col: string) => {
    store.addColumn(well, col);
    suggestAfter();
  };
  const remove = (well: WellId, col: string) => {
    store.removeColumn(well, col);
    suggestAfter();
  };

  const onDragStart = (event: DragStartEvent) => {
    const id = String(event.active.id);
    const name = id.startsWith('col:')
      ? id.slice(4)
      : id.startsWith('chip:')
        ? id.split(':')[2]
        : null;
    setActive(columns.find((c) => c.name === name) ?? null);
  };

  const onDragEnd = (event: DragEndEvent) => {
    setActive(null);
    const activeId = String(event.active.id);
    const overId = event.over ? String(event.over.id) : null;
    if (!overId) return;

    // Reorder inside the metric well.
    if (activeId.startsWith('chip:metric:') && overId.startsWith('chip:metric:')) {
      const from = mapping.valueCols.indexOf(activeId.split(':')[2]);
      const to = mapping.valueCols.indexOf(overId.split(':')[2]);
      if (from !== -1 && to !== -1 && from !== to) {
        store.commit({
          mapping: { ...mapping, valueCols: arrayMove(mapping.valueCols, from, to) },
        });
      }
      return;
    }

    // Source chip dropped on a well (or on a chip inside a well).
    if (!activeId.startsWith('col:')) return;
    const col = columns.find((c) => c.name === activeId.slice(4));
    if (!col) return;
    const well: WellId | null = overId.startsWith('well:')
      ? (overId.slice(5) as WellId)
      : overId.startsWith('chip:')
        ? (overId.split(':')[1] as WellId)
        : null;
    if (well === null || !wellAccepts(well, col).ok) return;
    add(well, col.name);
  };

  const mappedNames = new Set([...groupsOf(mapping), ...mapping.valueCols]);

  return (
    <DndContext
      sensors={sensors}
      onDragStart={onDragStart}
      onDragEnd={onDragEnd}
      onDragCancel={() => setActive(null)}
    >
      <div className="flex flex-col gap-3">
        <div>
          <p className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {t('mapper.resultColumns')}
          </p>
          {columns.length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('mapper.runFirst')}</p>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {columns.map((col) => (
                <SourceChip key={col.name} column={col} mapped={mappedNames.has(col.name)} />
              ))}
            </div>
          )}
        </div>

        <MappingWells
          columns={columns}
          mapping={mapping}
          activeColumn={active}
          onAdd={add}
          onRemove={remove}
        />
      </div>

      <DragOverlay>
        {active && (
          <span className="rounded-full border border-primary bg-background px-2.5 py-0.5 text-xs shadow">
            {active.label ?? active.name}
          </span>
        )}
      </DragOverlay>
    </DndContext>
  );
}
