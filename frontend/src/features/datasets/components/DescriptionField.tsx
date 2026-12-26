import { useTranslation } from 'react-i18next';
import { Label } from '@/shared/ui/label';
import { DESCRIPTION_CAP } from '../schemas';

/** What a field, a metric or a segment means, for people and for the assistant. */
export function DescriptionField({
  id,
  value,
  onChange,
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation('models');
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{t('meaning.description')}</Label>
      <textarea
        id={id}
        rows={2}
        maxLength={DESCRIPTION_CAP}
        value={value}
        placeholder={t('meaning.placeholder')}
        onChange={(event) => onChange(event.target.value)}
        className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      />
    </div>
  );
}
