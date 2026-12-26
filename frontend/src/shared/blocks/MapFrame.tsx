import { type ReactNode, useRef, useState } from 'react';
import type { Drawing } from './brazil-map';
import { blockTexts } from './texts';

const CLOSEST = 16;
const STEP = 1.6;
const ARROWS: Record<string, [number, number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

interface Seen {
  zoom: number;
  /** The middle of what is seen, from 0 to 1. */
  x: number;
  y: number;
}
const WHOLE: Seen = { zoom: 1, x: 0.5, y: 0.5 };

function within({ zoom, x, y }: Seen): Seen {
  const half = 0.5 / zoom;
  const keep = (n: number) => Math.min(1 - half, Math.max(half, n));
  return { zoom, x: keep(x), y: keep(y) };
}

/** A drawing that comes closer with its buttons, and moves by dragging or with the arrows. */
export function MapFrame({
  view,
  label,
  canZoom,
  children,
}: {
  view: Drawing['view'];
  label?: string;
  canZoom: boolean;
  children: (zoom: number) => ReactNode;
}) {
  const texts = blockTexts();
  const [seen, setSeen] = useState(WHOLE);
  const drag = useRef<{ x: number; y: number; from: Seen; hasMoved: boolean } | null>(null);
  const [left = 0, top = 0, width = 1, height = 1] = view.split(' ').map(Number);
  const { zoom } = seen;
  const [w, h] = [width / zoom, height / zoom];
  const box = `${left + seen.x * width - w / 2} ${top + seen.y * height - h / 2} ${w} ${h}`;
  const closer = (by: number) =>
    setSeen((now) => within({ ...now, zoom: Math.min(CLOSEST, Math.max(1, now.zoom * by)) }));

  return (
    <div className="map-frame">
      <svg
        className={zoom > 1 ? 'brazil map-closer' : 'brazil'}
        viewBox={box}
        role="group"
        aria-label={label}
        tabIndex={zoom > 1 ? 0 : undefined}
        onKeyDown={(event) => {
          const way = ARROWS[event.key];
          if (!way || zoom === 1) return;
          event.preventDefault();
          setSeen((now) =>
            within({
              ...now,
              x: now.x + (way[0] * 0.2) / now.zoom,
              y: now.y + (way[1] * 0.2) / now.zoom,
            }),
          );
        }}
        onPointerDown={(event) => {
          if (zoom > 1 && event.button === 0)
            drag.current = { x: event.clientX, y: event.clientY, from: seen, hasMoved: false };
        }}
        onPointerMove={(event) => {
          const start = drag.current;
          if (!start) return;
          const [dx, dy] = [event.clientX - start.x, event.clientY - start.y];
          if (!start.hasMoved && Math.hypot(dx, dy) < 5) return;
          if (!start.hasMoved) event.currentTarget.setPointerCapture?.(event.pointerId);
          start.hasMoved = true;
          const shown = event.currentTarget.getBoundingClientRect();
          // The drawing keeps its shape, so only one of the sides fills the space.
          const unit = Math.max(w / (shown.width || 1), h / (shown.height || 1));
          setSeen(
            within({
              zoom,
              x: start.from.x - (dx * unit) / width,
              y: start.from.y - (dy * unit) / height,
            }),
          );
        }}
        onPointerUp={() => {
          if (!drag.current?.hasMoved) drag.current = null;
        }}
        onPointerCancel={() => {
          drag.current = null;
        }}
        // The end of a drag is not a click on the place under it.
        onClickCapture={(event) => {
          if (drag.current?.hasMoved) event.stopPropagation();
          drag.current = null;
        }}
      >
        {children(zoom)}
      </svg>
      {canZoom && (
        <div className="map-zoom" role="group" aria-label={texts.zoom}>
          <button
            type="button"
            aria-label={texts.closer}
            disabled={zoom >= CLOSEST}
            onClick={() => closer(STEP)}
          >
            <span aria-hidden="true">+</span>
          </button>
          <button
            type="button"
            aria-label={texts.farther}
            disabled={zoom === 1}
            onClick={() => closer(1 / STEP)}
          >
            <span aria-hidden="true">−</span>
          </button>
          <button
            type="button"
            aria-label={texts.wholeMap}
            disabled={zoom === 1}
            onClick={() => setSeen(WHOLE)}
          >
            <span aria-hidden="true">⤢</span>
          </button>
        </div>
      )}
    </div>
  );
}

/** What a map says while it has no drawing. */
export function MapWait({ hasFailed, retry }: { hasFailed: boolean; retry: () => void }) {
  const texts = blockTexts();
  return (
    <div className="brazil brazil-wait" role="status">
      {hasFailed ? texts.mapFailed : texts.mapLoading}
      {hasFailed && (
        <button type="button" onClick={retry}>
          {texts.retry}
        </button>
      )}
    </div>
  );
}
