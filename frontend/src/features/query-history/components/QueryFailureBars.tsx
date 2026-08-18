/**
 * Runs per day, with the failed share stacked on top — the "is it getting
 * worse?" chart of the performance panel.
 *
 * Hand-rolled SVG for the same reason UsageBars is: this is a settings panel
 * showing two numbers a day for at most ninety days, and pulling the ECharts
 * runtime into that route would cost more than the whole page.
 *
 * The stack (not two side-by-side bars) is deliberate: the question is what
 * FRACTION failed, and a stacked column answers it without reading two
 * heights against each other.
 */
import { useTranslation } from 'react-i18next';
import type { QueryStatsDay } from '../types';

const BAR = 4;
const GAP = 2;
const COLUMN = BAR + GAP;
const HEIGHT = 100;

export function QueryFailureBars({ days }: { days: QueryStatsDay[] }) {
  const { t, i18n } = useTranslation('queryHistory');

  if (days.length === 0) {
    return null;
  }

  // Floor of 1 keeps an all-zero window from dividing by zero and from
  // drawing a full-height row of nothing.
  const peak = Math.max(1, ...days.map((day) => day.runs));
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
        aria-label={t('stats.chart.label')}
        viewBox={`0 0 ${width} ${HEIGHT}`}
        preserveAspectRatio="none"
        className="h-32 w-full"
      >
        {days.map((day, index) => {
          const x = index * COLUMN;
          const total = (day.runs / peak) * HEIGHT;
          const failed = (day.failed / peak) * HEIGHT;

          return (
            <g key={day.date}>
              {/* A hairline for empty days: a zero still marks a day that
                  existed rather than a missing column. */}
              <rect
                x={x}
                y={HEIGHT - Math.max(total, 1)}
                width={BAR}
                height={Math.max(total, 1)}
                className="fill-primary opacity-40"
              />
              {day.failed > 0 && (
                <rect
                  x={x}
                  y={HEIGHT - Math.max(failed, 1)}
                  width={BAR}
                  height={Math.max(failed, 1)}
                  className="fill-destructive"
                />
              )}
            </g>
          );
        })}
      </svg>

      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span>{formatDay(days[0].date)}</span>
        <span className="flex items-center gap-3">
          <span className="flex items-center gap-1.5">
            <span aria-hidden className="h-2 w-2 rounded-sm bg-primary opacity-40" />
            {t('stats.chart.runs')}
          </span>
          <span className="flex items-center gap-1.5">
            <span aria-hidden className="h-2 w-2 rounded-sm bg-destructive" />
            {t('stats.chart.failed')}
          </span>
        </span>
        <span>{formatDay(days[days.length - 1].date)}</span>
      </div>

      {/* The same data in text, for anyone who cannot see the bars. */}
      <ul className="sr-only">
        {days.map((day) => (
          <li key={day.date}>
            {t('stats.chart.day', {
              date: formatDay(day.date),
              runs: day.runs,
              failed: day.failed,
            })}
          </li>
        ))}
      </ul>
    </div>
  );
}
