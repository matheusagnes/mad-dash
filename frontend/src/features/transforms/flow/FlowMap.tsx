/* eslint-disable react-hooks/refs -- the refs and listeners of dnd-kit are made to be spread while
 * drawing, which the rule takes for reading a ref. */
import { useDraggable, useDroppable } from '@dnd-kit/core';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { ICONS, sentence } from './describe';
import { beside, placed, type Arrow, type Flow, type Placed } from './flow';

const WIDE = 192;
const HIGH = 60;
const BETWEEN = 56;
const GAP = 20;

const ARROWS = ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'];
const left = ({ column }: Placed) => column * (WIDE + BETWEEN);
const top = ({ row }: Placed) => row * (HIGH + GAP);

interface Props {
  flow: Flow;
  chosen: string | null;
  unfinished: string | null;
  onChoose: (id: string) => void;
  /** Without it the drawing is only to look at. */
  onRemove?: (id: string) => void;
}

/**
 * The blocks and what goes from one to another. The lines are a picture under buttons: the arrows of
 * the keyboard go through the blocks, and the list beside it says and does the same.
 */
export function FlowMap({ flow, chosen, unfinished, onChoose, onRemove }: Props) {
  const { t } = useTranslation('transforms');
  const box = useRef<HTMLDivElement>(null);
  const all = placed(flow);
  const at = new Map(all.map((one) => [one.block.id.toLowerCase(), one]));
  const width = Math.max(...all.map(left)) + WIDE + 16;
  const height = Math.max(...all.map(top)) + HIGH;
  const focusable = chosen !== null && at.has(chosen.toLowerCase()) ? chosen : all[0].block.id;

  const onKeyDown = (event: React.KeyboardEvent, id: string) => {
    if (event.key === 'Delete' && onRemove) {
      event.preventDefault();
      onRemove(id);
      return;
    }
    if (!ARROWS.includes(event.key)) return;
    event.preventDefault();
    const next = beside(all, id, event.key as Arrow);
    if (next === null) return;
    onChoose(next);
    box.current?.querySelector<HTMLElement>(`[data-block="${CSS.escape(next)}"]`)?.focus();
  };

  return (
    <div
      ref={box}
      role="group"
      aria-label={t('flow.map')}
      className="relative overflow-auto rounded-lg border border-border bg-muted/30 p-4"
    >
      <div className="relative" style={{ width, height }}>
        <svg aria-hidden width={width} height={height} className="absolute inset-0">
          {all.flatMap((to) =>
            to.block.from.map((id, place) => {
              const from = at.get(id.toLowerCase());
              if (!from) return null;
              const [x1, y1] = [left(from) + WIDE, top(from) + HIGH / 2];
              const [x2, y2] = [left(to), top(to) + HIGH / 2];
              const bend = Math.max(24, (x2 - x1) / 2);
              const isLit = [from.block.id, to.block.id].includes(chosen ?? '');
              return (
                <path
                  key={`${id}>${to.block.id}>${place}`}
                  d={`M ${x1} ${y1} C ${x1 + bend} ${y1}, ${x2 - bend} ${y2}, ${x2} ${y2}`}
                  fill="none"
                  strokeWidth={isLit ? 2 : 1.5}
                  className={isLit ? 'stroke-primary' : 'stroke-muted-foreground/50'}
                />
              );
            }),
          )}
        </svg>
        {all.map((one) => (
          <Node
            key={one.block.id}
            one={one}
            isChosen={one.block.id === chosen}
            isResult={one.block.id === flow.result}
            isUnfinished={one.block.id === unfinished}
            canChange={onRemove !== undefined}
            tabIndex={one.block.id === focusable ? 0 : -1}
            onChoose={onChoose}
            onKeyDown={onKeyDown}
          />
        ))}
      </div>
    </div>
  );
}

function Node({
  one,
  isChosen,
  isResult,
  isUnfinished,
  canChange,
  tabIndex,
  onChoose,
  onKeyDown,
}: {
  one: Placed;
  isChosen: boolean;
  isResult: boolean;
  isUnfinished: boolean;
  canChange: boolean;
  tabIndex: number;
  onChoose: (id: string) => void;
  onKeyDown: (event: React.KeyboardEvent, id: string) => void;
}) {
  const { t } = useTranslation('transforms');
  const { block } = one;
  const Icon = ICONS[block.kind];
  const drop = useDroppable({ id: `block:${block.id}`, disabled: !canChange });
  const link = useDraggable({ id: `link:${block.id}` });
  const says = sentence(block, t);
  const marks = [isResult && t('flow.isResult'), isUnfinished && t('flow.isUnfinished')].filter(
    (mark) => mark !== false,
  );

  return (
    <div
      ref={drop.setNodeRef}
      className={cn(
        'absolute flex rounded-lg border bg-card shadow-sm',
        isUnfinished ? 'border-dashed border-destructive' : 'border-border',
        isChosen && 'border-primary ring-1 ring-primary',
        drop.isOver && 'ring-2 ring-primary',
      )}
      style={{ left: left(one), top: top(one), width: WIDE, height: HIGH }}
    >
      <button
        type="button"
        data-block={block.id}
        tabIndex={tabIndex}
        aria-pressed={isChosen}
        aria-label={[block.id, says, ...marks].join('. ')}
        title={says}
        onClick={() => onChoose(block.id)}
        onKeyDown={(event) => onKeyDown(event, block.id)}
        className="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-3 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <Icon aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0">
          <span className="block truncate text-sm font-medium">{block.id}</span>
          <span className="block truncate text-xs text-muted-foreground">
            {isResult ? t('flow.isResult') : says}
          </span>
        </span>
      </button>
      {/* For a mouse only: the field of what a block reads does the same. */}
      {canChange && (
        <span
          ref={link.setNodeRef}
          {...link.listeners}
          aria-hidden
          title={t('flow.dragLink')}
          className="absolute -right-2 top-1/2 h-4 w-4 -translate-y-1/2 cursor-grab touch-none rounded-full border-2 border-primary bg-background"
        />
      )}
    </div>
  );
}
