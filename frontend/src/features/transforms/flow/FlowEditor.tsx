import {
  DndContext,
  PointerSensor,
  useDraggable,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core';
import { useQueryClient } from '@tanstack/react-query';
import { GripVertical } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import type { SqlRunResult } from '@/features/widgets/types';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { ErrorBox, useProblem } from '../components/ErrorBox';
import { BlockPanel } from './BlockPanel';
import { previewKey } from './BlockRows';
import { columnsOf, type Tables } from './columns';
import { ICONS } from './describe';
import {
  addAfter,
  addTable,
  comesFrom,
  connect,
  find,
  freeId,
  remove,
  STEPS,
  type Flow,
  type StepKind,
} from './flow';
import { FlowList } from './FlowList';
import { FlowMap } from './FlowMap';
import type { Drawing } from './use-drawing';

/** The blocks that a table is made of, as a drawing and as a list that do the same. */
export function FlowEditor({
  source,
  drawing,
  tables,
}: {
  source: string;
  drawing: Drawing;
  tables: Tables;
}) {
  const client = useQueryClient();
  const { t } = useTranslation('transforms');
  const problem = useProblem();
  const isPhone = useMediaQuery(PHONE);
  const [picked, setPicked] = useState<string | null>(null);
  // A click is not a drag.
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }));
  const { flow, unfinished } = drawing;

  if (drawing.error) return <ErrorBox error={drawing.error} retry={drawing.retry} />;
  if (!flow) return <Skeleton className="h-64" />;
  const chosen = picked !== null && find(flow, picked) ? picked : flow.result || null;

  // What SQL gives is known after somebody saw its rows.
  const seen = (id: string) =>
    client.getQueryData<SqlRunResult>(previewKey(source, flow, id))?.columns ?? null;
  const start = (name: string) => {
    drawing.change(addTable(flow, name));
    setPicked(name);
  };
  const add = (after: string, kind: StepKind) => {
    const id = freeId(flow, t(`flow.ids.${kind}`));
    drawing.change(addAfter(flow, after, kind, id));
    setPicked(id);
  };
  const take = (id: string) => {
    drawing.change(remove(flow, id));
    setPicked(null);
  };
  const drop = ({ active, over }: DragEndEvent) => {
    const [what, ...rest] = String(active.id).split(':');
    const name = rest.join(':');
    const onto = over ? String(over.id).slice('block:'.length) : null;
    if (onto === null) return;
    const block = find(flow, onto);
    if (!block) return;
    if (what === 'step') add(onto, name as StepKind);
    else if (what === 'link' && !comesFrom(flow, name, onto)) {
      drawing.change(link(flow, name, onto));
      setPicked(onto);
    }
  };

  const others = tables.filter(({ name }) => !find(flow, name));
  const lists = {
    flow,
    chosen,
    unfinished: unfinished?.block ?? null,
    onChoose: setPicked,
    onRemove: take,
  };
  return (
    <DndContext sensors={sensors} onDragEnd={drop}>
      <div className="flex min-w-0 flex-col gap-4">
        <Palette tables={others} canStep={flow.blocks.length > 0 && !isPhone} onTable={start} />
        {flow.blocks.length === 0 ? (
          <p className="rounded-lg border border-dashed border-border p-8 text-center text-sm text-muted-foreground">
            {t(tables.length === 0 ? 'flow.noTables' : 'flow.empty')}
          </p>
        ) : (
          <div className="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,1fr)_19rem]">
            <div className="flex min-w-0 flex-col gap-4">
              {!isPhone && <FlowMap {...lists} />}
              {!isPhone && <State drawing={drawing} />}
              {isPhone && <FlowList {...lists} onAdd={add} />}
              {isPhone && <State drawing={drawing} />}
              {chosen !== null && (
                <BlockPanel
                  key={chosen}
                  source={source}
                  flow={flow}
                  id={chosen}
                  columnsOf={(id) => columnsOf(flow, id, tables, seen)}
                  onChange={drawing.change}
                  onChoose={setPicked}
                  onAdd={add}
                  onRemove={take}
                />
              )}
            </div>
            {!isPhone && (
              <div className="min-w-0 self-start lg:max-h-[80vh] lg:overflow-y-auto lg:p-0.5">
                <FlowList {...lists} onAdd={add} />
              </div>
            )}
          </div>
        )}
        {drawing.failed !== null && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {problem(drawing.failed)}
          </p>
        )}
      </div>
    </DndContext>
  );
}

/** A join takes the block in its second place, unless that is the one that it already has. */
function link(flow: Flow, from: string, to: string): Flow {
  const block = find(flow, to);
  if (!block || block.kind === 'table' || block.kind === 'sql') return flow;
  return connect(flow, to, block.kind === 'join' && block.from[0] ? 1 : 0, from);
}

function State({ drawing }: { drawing: Drawing }) {
  const { t } = useTranslation('transforms');
  const { unfinished, loose } = drawing;
  return (
    <div role="status" className="flex flex-col gap-1 text-sm empty:hidden">
      {unfinished && (
        <p className="text-foreground">
          {t(`flow.problems.${unfinished.reason}`, {
            block: unfinished.block,
            defaultValue: t('flow.problems.other', { block: unfinished.block }),
          })}
        </p>
      )}
      {!unfinished && loose.length > 0 && (
        <p className="text-muted-foreground">
          {t('flow.loose', { what: loose.join(', '), count: loose.length })}
        </p>
      )}
    </div>
  );
}

function Palette({
  tables,
  canStep,
  onTable,
}: {
  tables: Tables;
  canStep: boolean;
  onTable: (name: string) => void;
}) {
  const { t } = useTranslation('transforms');
  const id = useId();
  return (
    <div className="flex flex-wrap items-end gap-3">
      <div className="flex min-w-0 flex-col gap-1.5">
        <Label htmlFor={id}>{t('flow.addTable')}</Label>
        <NativeSelect
          id={id}
          className="max-w-full"
          value=""
          disabled={tables.length === 0}
          onChange={(event) => onTable(event.target.value)}
        >
          <option value="" disabled>
            {t('flow.choose')}
          </option>
          {tables.map(({ name }) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </NativeSelect>
      </div>
      {canStep && (
        <div className="flex min-w-0 flex-col gap-1.5">
          <p className="text-xs text-muted-foreground">{t('flow.drag')}</p>
          <div aria-hidden className="flex flex-wrap gap-1.5">
            {STEPS.map((kind) => (
              <Piece key={kind} kind={kind} />
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

/** For a mouse: the menu of each block adds the same without dragging. */
function Piece({ kind }: { kind: StepKind }) {
  const { t } = useTranslation('transforms');
  const { setNodeRef, listeners, transform, isDragging } = useDraggable({ id: `step:${kind}` });
  const Icon = ICONS[kind];
  return (
    <span
      ref={setNodeRef}
      {...listeners}
      style={transform ? { transform: `translate(${transform.x}px, ${transform.y}px)` } : undefined}
      className={`flex h-9 cursor-grab touch-none select-none items-center gap-1.5 rounded-md border border-border bg-card px-2 text-xs ${isDragging ? 'relative z-20 opacity-80 shadow-md' : ''}`}
    >
      <GripVertical className="h-3.5 w-3.5 text-muted-foreground" />
      <Icon className="h-3.5 w-3.5" />
      {t(`flow.kinds.${kind}`)}
    </span>
  );
}
