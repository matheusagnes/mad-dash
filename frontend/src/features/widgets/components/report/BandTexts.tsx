import { useTranslation } from 'react-i18next';
import type { ReportBand } from '../../types';
import { TextField } from '../prefs/fields';

const SIDES = ['left', 'center', 'right'] as const;

/** The three texts at the top or at the bottom of each page. */
export function BandTexts({
  band,
  onChange,
  onBlur,
}: {
  band: ReportBand;
  onChange: (band: ReportBand, side: string) => void;
  onBlur?: () => void;
}) {
  const { t } = useTranslation('builder');
  return (
    <>
      {SIDES.map((side) => (
        <TextField
          key={side}
          label={t(`report.sides.${side}`)}
          maxLength={200}
          value={band[side]}
          onChange={(text) => onChange({ ...band, [side]: text }, side)}
          onBlur={onBlur}
        />
      ))}
    </>
  );
}
