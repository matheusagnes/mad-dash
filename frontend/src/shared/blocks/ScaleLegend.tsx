import type { BlockFormat, Look } from './types';
import { formatNumber } from './format';
import { blockTexts } from './texts';

/** What the colors of a scale go from and to, with the square that means no data. */
export function ScaleLegend({
  cells,
  format,
  hasGaps,
}: {
  cells: Array<{ value: number; shade?: Look | null }>;
  format?: BlockFormat;
  hasGaps?: boolean;
}) {
  if (cells.length === 0) return null;
  const sorted = [...cells].sort((a, b) => a.value - b.value);
  const [least, most] = [sorted[0]!, sorted[sorted.length - 1]!];
  const isDiverging = cells.some((cell) => cell.shade?.tone);
  const leastTone = least.shade?.tone ?? (most.shade?.tone === 'pos' ? 'neg' : 'pos');
  const mostTone = most.shade?.tone ?? (least.shade?.tone === 'neg' ? 'pos' : 'neg');
  return (
    <div className="scale-legend">
      <span>{formatNumber(least.value, format)}</span>
      <span
        aria-hidden="true"
        className={
          isDiverging
            ? `scale-ramp scale-both scale-from-${leastTone} scale-to-${mostTone}`
            : 'scale-ramp'
        }
      />
      <span>{formatNumber(most.value, format)}</span>
      {hasGaps && (
        <span className="scale-none">
          <span aria-hidden="true" className="scale-gap" /> {blockTexts().noData}
        </span>
      )}
    </div>
  );
}
