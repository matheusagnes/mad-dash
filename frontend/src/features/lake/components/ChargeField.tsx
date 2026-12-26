import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Label } from '@/shared/ui/label';
import { useSay } from '../lib/say';

const GIGA = 1024 ** 3;
const SIZES = [0, GIGA, 10 * GIGA, 100 * GIGA, 1024 * GIGA, 10 * 1024 * GIGA];

/** The most that one copy may read of a database that charges for it. */
export function ChargeField({
  value,
  onChange,
}: {
  value: number;
  onChange: (maxBytes: number) => void;
}) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const sizes = [...new Set([...SIZES, value])].sort((a, b) => a - b);

  return (
    <div className="flex max-w-xs flex-col gap-1.5">
      <Label htmlFor="lake-charge">{t('charge.most')}</Label>
      <NativeSelect
        id="lake-charge"
        value={value}
        aria-describedby="lake-charge-hint"
        onChange={(event) => onChange(Number(event.target.value))}
      >
        {sizes.map((size) => (
          <option key={size} value={size}>
            {size === 0 ? t('charge.same') : say.size(size)}
          </option>
        ))}
      </NativeSelect>
      <p id="lake-charge-hint" className="text-xs text-muted-foreground">
        {t('charge.hint')}
      </p>
    </div>
  );
}
