// "Marcar evento aqui": turning a click on a chart point into a pre-filled date.
//
// The x-axis of a rendered block is a list of BUCKET LABELS the server already
// produced (`2026-08-14`, `2026-08-14 00:00:00`, `2026-08`, `2026`). Reading
// one back into the shape the event form wants is the whole job — the studio
// never re-derives a bucket, it only reuses the label the backend drew.

import type { Block } from '@/shared/blocks/types';

/** Leading date/datetime of a bucket label, if it has one. */
const LABEL = /^(\d{4})(?:-(\d{2})(?:-(\d{2})(?:[ T](\d{2}):(\d{2}))?)?)?/;

/** Block types whose x-axis can carry event markers (mirror of the backend). */
const ANNOTATABLE = new Set(['line', 'area', 'bar', 'bars', 'combo', 'trend']);

/**
 * The block's category axis when it is a TEMPORAL one, else null.
 *
 * Same rule the backend annotator applies: every label must parse and they
 * must ascend. A category chart of product names — or a date chart ordered by
 * value — offers no "mark an event here", because there is no "here".
 */
export function temporalAxisOf(block: Block | undefined): string[] | null {
  if (!block || !ANNOTATABLE.has(block.type)) return null;
  if ('horizontal' in block && block.horizontal === true) return null;

  const labels =
    'xLabels' in block && Array.isArray(block.xLabels)
      ? block.xLabels
      : 'categories' in block && Array.isArray(block.categories)
        ? block.categories
        : block.type === 'bar' && 'data' in block
          ? block.data.map((d) => d.label)
          : null;

  if (!labels || labels.length < 2) return null;

  let previous = -Infinity;
  for (const label of labels) {
    const at = instantOf(label);
    if (at === null || at <= previous) return null;
    previous = at;
  }

  return labels;
}

/**
 * The value an event form's date field should start at for bucket `index`:
 * 'YYYY-MM-DD', or 'YYYY-MM-DDTHH:mm' when the bucket itself carries a time
 * of day (an hourly chart) — a marker on an hourly axis pinned to midnight
 * would sit at the wrong end of the day.
 */
export function eventDateAt(labels: string[], index: number): string | null {
  const label = labels[index];
  if (label === undefined) return null;

  const m = LABEL.exec(label.trim());
  if (!m) return null;

  const year = m[1];
  const month = m[2] ?? '01';
  const day = m[3] ?? '01';
  const date = `${year}-${month}-${day}`;

  // Midnight is what a DAY bucket means; only a real time of day survives.
  if (m[4] !== undefined && !(m[4] === '00' && m[5] === '00')) {
    return `${date}T${m[4]}:${m[5]}`;
  }
  return date;
}

/** A label's instant in epoch ms, or null when it is not a date at all. */
function instantOf(label: string): number | null {
  const m = LABEL.exec(label.trim());
  if (!m) return null;
  const year = Number(m[1]);
  // Same plausible-year guard the backend uses: without it a bar chart of
  // numeric categories would read as an ascending year axis.
  if (year < 1900 || year > 2200) return null;
  const at = Date.UTC(
    year,
    Number(m[2] ?? '01') - 1,
    Number(m[3] ?? '01'),
    Number(m[4] ?? '0'),
    Number(m[5] ?? '0'),
  );
  return Number.isNaN(at) ? null : at;
}

/** 'YYYY-MM-DD' for today, in the browser's clock. */
export function today(): string {
  const now = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}
