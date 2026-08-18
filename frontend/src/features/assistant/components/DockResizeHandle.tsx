/**
 * Drag handle on the dock's LEFT edge (the dock is the right rail, so its left
 * border is the one that moves).
 *
 * Pointer events, not mouse events: `setPointerCapture` keeps the drag alive
 * when the cursor leaves the 6px strip — which it always does — and gives us
 * pen/touch for free. The width is written straight to the store on every
 * move, so the canvas's ResizeObserver re-measures the grid live instead of
 * snapping at drop.
 *
 * Double-click resets to the default width, which is the escape hatch for a
 * dock dragged to an unusable size.
 *
 * The hit area is wider than the visual line (6px vs 1px) because a 1px
 * grab target is a usability bug; the affordance only paints on hover/drag.
 */
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useUiStore } from '@/app/ui-store';
import { cn } from '@/lib/cn';

export function DockResizeHandle() {
  const { t } = useTranslation();
  const setAssistantWidth = useUiStore((state) => state.setAssistantWidth);
  const resetAssistantWidth = useUiStore((state) => state.resetAssistantWidth);
  const [dragging, setDragging] = useState(false);
  // Captured at pointerdown: dragging LEFT must GROW the dock, so the delta is
  // subtracted from the starting width.
  const origin = useRef<{ x: number; width: number } | null>(null);

  const onPointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    origin.current = { x: event.clientX, width: useUiStore.getState().assistantWidth };
    // jsdom implements none of the pointer-capture API — feature-detect rather
    // than let a test environment throw inside an event handler.
    if (typeof event.currentTarget.setPointerCapture === 'function') {
      event.currentTarget.setPointerCapture(event.pointerId);
    }
    setDragging(true);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    if (origin.current === null) return;
    setAssistantWidth(origin.current.width - (event.clientX - origin.current.x));
  };

  const stop = (event: React.PointerEvent<HTMLDivElement>) => {
    if (origin.current === null) return;
    origin.current = null;
    setDragging(false);
    if (
      typeof event.currentTarget.hasPointerCapture === 'function' &&
      event.currentTarget.hasPointerCapture(event.pointerId)
    ) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
  };

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={t('assistant:resize.label')}
      title={t('assistant:resize.hint')}
      data-testid="assistant-resize-handle"
      data-dragging={dragging ? 'true' : undefined}
      className={cn(
        // Hidden below the desktop breakpoint: the dock is full-screen there,
        // so there is no edge to drag and a col-resize strip over the
        // conversation would only steal touches.
        'group absolute inset-y-0 -left-[3px] z-30 hidden w-1.5 cursor-col-resize touch-none lg:block',
        // Nothing paints until the pointer is on it (or the drag is live) —
        // the border of the aside is the resting affordance.
        'after:absolute after:inset-y-0 after:left-1/2 after:w-px after:-translate-x-1/2 after:bg-primary after:opacity-0 after:transition-opacity hover:after:opacity-100',
        dragging && 'after:opacity-100',
      )}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={stop}
      onPointerCancel={stop}
      onDoubleClick={resetAssistantWidth}
    />
  );
}
