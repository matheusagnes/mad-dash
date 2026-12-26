import { type KeyboardEvent, type PointerEvent, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { NARROWEST, WIDEST } from './view';

const STEP = 16;

/** The edge of a header, which makes its column wider or narrower. */
export function WidthHandle({
  label,
  width,
  onWidth,
}: {
  label: string;
  /** Undefined while nobody chose one. */
  width: number | undefined;
  onWidth: (width: number | null) => void;
}) {
  const { t } = useTranslation('table');
  const drag = useRef<{ x: number; width: number } | null>(null);
  const now = (element: HTMLElement) => element.closest('th')?.offsetWidth ?? NARROWEST;

  const press = (event: KeyboardEvent<HTMLElement>) => {
    const by = { ArrowRight: STEP, ArrowLeft: -STEP }[event.key];
    if (event.key === 'Escape' && width !== undefined) onWidth(null);
    else if (by) onWidth(now(event.currentTarget) + by);
    else return;
    event.preventDefault();
    event.stopPropagation();
  };
  const move = (event: PointerEvent) => {
    if (drag.current) onWidth(drag.current.width + event.clientX - drag.current.x);
  };

  return (
    <span
      role="separator"
      aria-orientation="vertical"
      aria-label={t('width', { column: label })}
      aria-valuemin={NARROWEST}
      aria-valuemax={WIDEST}
      aria-valuenow={width ?? NARROWEST}
      aria-valuetext={width === undefined ? t('automatic') : `${width} px`}
      tabIndex={0}
      className="tblh-width"
      title={t('widthHint')}
      onKeyDown={press}
      onDoubleClick={() => onWidth(null)}
      onPointerDown={(event) => {
        event.preventDefault();
        event.currentTarget.setPointerCapture?.(event.pointerId);
        drag.current = { x: event.clientX, width: now(event.currentTarget) };
      }}
      onPointerMove={move}
      onPointerUp={() => {
        drag.current = null;
      }}
      onPointerCancel={() => {
        drag.current = null;
      }}
    />
  );
}
