/**
 * The by-day bar chart for the usage panel — deliberately hand-rolled SVG
 * rather than the shared block renderer.
 *
 * WHY NOT `@/shared/blocks`: every chart block there goes through ECharts,
 * which mounts a canvas, needs a ResizeObserver and pulls the whole charting
 * runtime into the settings route. This chart shows two numbers a day for at
 * most ninety days and never needs a legend, a zoom or a tooltip engine — a
 * few dozen `<rect>` elements say the same thing, render in a settings panel
 * without a layout pass, and stay readable to a screen reader.
 *
 * The `viewBox` is in bar units and the element is sized with CSS, so the
 * chart is fluid without any measurement: `preserveAspectRatio="none"`
 * stretches the units to whatever width the panel has. Bars are square-
 * cornered precisely because of that stretch — a rounded corner would smear.
 *
 * Accessibility: the SVG is one labelled image, and the same data is also
 * exposed as a screen-reader-only list, because a bar chart read out as
 * "graphic" alone is worthless.
 */
import { useTranslation } from 'react-i18next';
import type { UsageDay } from '../types';

/** Bar-unit geometry. Two bars plus a gap make one day column. */
const BAR = 3;
const GAP = 2;
const COLUMN = BAR * 2 + GAP;
const HEIGHT = 100;

export function UsageBars({ days }: { days: UsageDay[] }) {
  const { t, i18n } = useTranslation('settings');

  if (days.length === 0) {
    return null;
  }

  // One shared scale for both series: views and renders must be comparable at
  // a glance, and a per-series scale would make ten renders look like a
  // thousand views. The floor of 1 keeps an all-zero window from dividing by
  // zero and from drawing a full-height row of nothing.
  const peak = Math.max(1, ...days.map((day) => Math.max(day.views, day.renders)));
  const width = days.length * COLUMN;

  const formatDay = (iso: string) =>
    new Date(`${iso}T00:00:00`).toLocaleDateString(i18n.language, {
      day: '2-digit',
      month: 'short',
    });

  return (
    <div className="flex flex-col gap-2">
      <svg
        role="img"
        aria-label={t('usage.chart.label')}
        viewBox={`0 0 ${width} ${HEIGHT}`}
        preserveAspectRatio="none"
        className="h-32 w-full"
      >
        {days.map((day, index) => {
          const x = index * COLUMN;
          const views = (day.views / peak) * HEIGHT;
          const renders = (day.renders / peak) * HEIGHT;

          return (
            <g key={day.date}>
              {/* A hairline baseline for empty days, so a zero still reads as
                  a day that existed rather than as a missing column. */}
              <rect
                x={x}
                y={HEIGHT - Math.max(views, 1)}
                width={BAR}
                height={Math.max(views, 1)}
                className="fill-primary"
              />
              <rect
                x={x + BAR}
                y={HEIGHT - Math.max(renders, 1)}
                width={BAR}
                height={Math.max(renders, 1)}
                className="fill-muted-foreground opacity-50"
              />
            </g>
          );
        })}
      </svg>

      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span>{formatDay(days[0].date)}</span>
        <span className="flex items-center gap-3">
          <span className="flex items-center gap-1.5">
            <span aria-hidden className="h-2 w-2 rounded-sm bg-primary" />
            {t('usage.chart.views')}
          </span>
          <span className="flex items-center gap-1.5">
            <span aria-hidden className="h-2 w-2 rounded-sm bg-muted-foreground opacity-50" />
            {t('usage.chart.renders')}
          </span>
        </span>
        <span>{formatDay(days[days.length - 1].date)}</span>
      </div>

      {/* The chart's data in text, for anyone who cannot see the bars. */}
      <ul className="sr-only">
        {days.map((day) => (
          <li key={day.date}>
            {t('usage.chart.day', {
              date: formatDay(day.date),
              views: day.views,
              renders: day.renders,
            })}
          </li>
        ))}
      </ul>
    </div>
  );
}
