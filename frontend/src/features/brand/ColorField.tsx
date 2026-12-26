import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';

interface Props {
  label: string;
  /** Empty is the one of the product. */
  value: string;
  /** What the picker begins with. */
  starter: string;
  disabled?: boolean;
  onChange: (color: string) => void;
}

/** A color, or the one of the product. */
export function ColorField({ label, value, starter, disabled, onChange }: Props) {
  const { t } = useTranslation('brand');
  const id = useId();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Label htmlFor={id} className="w-24 text-sm font-normal sm:w-32">
        {label}
      </Label>
      <input
        id={id}
        type="color"
        className="h-9 w-12 cursor-pointer rounded border border-input bg-transparent p-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default"
        value={value === '' ? starter : value}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      />
      {value === '' ? (
        <span className="text-sm text-muted-foreground">{t('usualColor')}</span>
      ) : (
        <>
          <span className="hidden font-mono text-sm sm:inline">{value}</span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={disabled}
            aria-label={t('clearColor', { name: label })}
            onClick={() => onChange('')}
          >
            {t('clear')}
          </Button>
        </>
      )}
    </div>
  );
}
