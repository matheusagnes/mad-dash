import { useTranslation } from 'react-i18next';
import { backTo, type Reading } from '../table/reading';
import './points.css';

/** The clicks that lead to what is on the screen, each of them a way back. */
export function PointPath({
  reading,
  onRead,
}: {
  reading: Reading;
  onRead: (next: Reading) => void;
}) {
  const { t } = useTranslation('points');
  const path = reading.path ?? [];
  if (path.length === 0) return null;
  return (
    <nav className="pt-path" aria-label={t('path')}>
      <ol>
        <li>
          <button type="button" onClick={() => onRead(backTo(reading, 0))}>
            {t('start')}
          </button>
        </li>
        {path.map((step, index) => (
          <li key={index}>
            {index + 1 < path.length ? (
              <button type="button" onClick={() => onRead(backTo(reading, index + 1))}>
                {step.title}
              </button>
            ) : (
              <span aria-current="step">{step.title}</span>
            )}
          </li>
        ))}
      </ol>
    </nav>
  );
}
