// Auto-refresh cadence picker for the editor toolbar. The value is a
// DASHBOARD setting (persisted immediately via PATCH, not through the layout
// autosave) — it is not part of the published document, so viewers and embeds
// pick up a cadence change without a republish.
import { RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { REFRESH_INTERVALS } from '../hooks/useAutoRefresh';

/** Radix Select has no "empty value" item, so `off` stands in for null. */
const OFF = 'off';

interface Props {
  value: number | null | undefined;
  onChange: (value: number | null) => void;
  disabled?: boolean;
}

export function RefreshIntervalSelect({ value, onChange, disabled }: Props) {
  const { t } = useTranslation('dash');

  return (
    <Select
      value={value ? String(value) : OFF}
      onValueChange={(next) => onChange(next === OFF ? null : Number(next))}
      disabled={disabled}
    >
      <SelectTrigger className="h-9 w-auto gap-2" aria-label={t('refresh.label')}>
        <RefreshCw className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={OFF}>{t('refresh.off')}</SelectItem>
        {REFRESH_INTERVALS.map((seconds) => (
          <SelectItem key={seconds} value={String(seconds)}>
            {t(`refresh.options.${seconds}`)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
