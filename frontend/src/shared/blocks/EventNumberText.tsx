import { formatNumber } from './format';
import type { EventNumber } from './types';

/** "Revenue: 496 / 310", with what was wanted when it is of a goal. */
export function EventNumberText({ number }: { number: EventNumber }) {
  const format = number.format ?? undefined;
  return (
    <>
      {number.label}: <strong>{formatNumber(number.value, format)}</strong>
      {typeof number.target === 'number' && ` / ${formatNumber(number.target, format)}`}
    </>
  );
}
