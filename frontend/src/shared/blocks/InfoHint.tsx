/**
 * The ⓘ next to a KPI label or an executive card's title.
 *
 * It used to be a `title` attribute, which is a hover-only affordance: on a
 * touch screen the explanation of what a metric MEANS was simply unreachable.
 * This is a button that toggles a small popover, so the hint has a tap path —
 * while keeping `title` (native tooltip on a mouse) and `aria-label` (screen
 * readers) exactly as they were.
 *
 * Tailwind-free and dependency-free on purpose: it lives in the render layer
 * shared with the embed iframe (see scripts/check-shared-css.mjs). The look
 * comes from `.blk-hint*`, themed twice — styles/blocks-studio.css and
 * embed/embed.css.
 */
import { useState, type MouseEvent } from 'react';
import { Icon } from './Icon';

interface Props {
  text: string;
  /** Placement class of the host block (`kpi-info`, `trend-info`). */
  className: string;
  size?: number;
}

export function InfoHint({ text, className, size = 11 }: Props) {
  const [open, setOpen] = useState(false);

  return (
    <span className={`blk-hint ${className}`}>
      <button
        type="button"
        className="blk-hint-btn"
        // The label stays on the control, so nothing changes for assistive
        // tech; `title` keeps the instant hover tooltip on a pointer device.
        aria-label={text}
        title={text}
        aria-expanded={open}
        onClick={(event: MouseEvent) => {
          // A KPI card can be inside a drillable cell — explaining a metric
          // must never also navigate away from it.
          event.stopPropagation();
          setOpen((value) => !value);
        }}
        onBlur={() => setOpen(false)}
      >
        <Icon name="info" size={size} />
      </button>
      {open && (
        <span className="blk-hint-pop" role="tooltip">
          {text}
        </span>
      )}
    </span>
  );
}
