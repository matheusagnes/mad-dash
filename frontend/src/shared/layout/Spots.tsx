import { useTranslation } from 'react-i18next';
import { canonicalValue } from '../blocks/format';
import { type Answer, type Spot, spotOf } from './sources';

/** The numbers over a picture. They are read with their names, since the picture has none. */
export function Spots({
  spots,
  answers,
}: {
  spots: Spot[];
  /** Of the widgets of the spots, in their order. */
  answers: Array<Answer | undefined>;
}) {
  const { t } = useTranslation('filters');
  return spots.map((spot, i) => {
    const answer = answers[i];
    const number = spotOf(answer);
    const isComing = !number && answer?.status !== 'error' && !answer?.block;
    const name = answer?.name ?? '';
    const say = (number && canonicalValue(number)) ?? '–';
    return (
      <span
        key={spot.widget}
        className={[
          'picc-spot',
          spot.size && `picc-spot-${spot.size}`,
          spot.tone && `picc-spot-${spot.tone}`,
        ]
          .filter(Boolean)
          .join(' ')}
        style={{ left: `${spot.x}%`, top: `${spot.y}%` }}
        title={name}
        role="group"
        aria-label={`${spot.label || name}: ${isComing ? t('loading') : number ? say : t('noNumber')}`}
      >
        {spot.label && <small>{spot.label}</small>}
        {isComing ? '…' : say}
      </span>
    );
  });
}
