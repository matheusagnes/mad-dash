/** The theme of a dashboard. Like the refresh, it is live and needs no new version. */
import { Palette } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { useThemes } from './queries';

/** Radix Select has no empty value. No theme has this name: the server trims them. */
const USUAL = ' ';

interface Props {
  value: string | null | undefined;
  onChange: (name: string | null) => void;
  disabled?: boolean;
}

export function ThemeSelect({ value, onChange, disabled }: Props) {
  const { t } = useTranslation('brand');
  const themes = useThemes();
  if (!value && (themes.data ?? []).length === 0) return null;
  const names = (themes.data ?? []).map((theme) => theme.name);
  if (value && !names.includes(value)) names.push(value);

  return (
    <Select
      value={value ?? USUAL}
      onValueChange={(next) => onChange(next === USUAL ? null : next)}
      disabled={disabled}
    >
      <SelectTrigger className="h-9 w-auto max-w-48 gap-2" aria-label={t('themes.ofDashboard')}>
        <Palette className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={USUAL}>{t('themes.usual')}</SelectItem>
        {names.map((name) => (
          <SelectItem key={name} value={name}>
            {name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
