/**
 * The two governance chips every list carries: "Favoritos" and — where the
 * domain can be verified — "Verificado".
 *
 * They sit next to the collection chips and share their shape on purpose: a
 * list has ONE row of filters, and a user should not have to learn that stars
 * are filtered somewhere else than folders.
 */
import { BadgeCheck, Star } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';

function FilterChip({
  active,
  onClick,
  icon: Icon,
  label,
}: {
  active: boolean;
  onClick: () => void;
  icon: typeof Star;
  label: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={cn(
        'inline-flex shrink-0 items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors',
        active
          ? 'border-primary bg-primary/10 text-primary'
          : 'border-border text-muted-foreground hover:bg-accent hover:text-accent-foreground',
      )}
    >
      <Icon aria-hidden className="h-3.5 w-3.5" />
      {label}
    </button>
  );
}

export function GovernanceFilters({
  favorite,
  onFavoriteChange,
  verified,
  onVerifiedChange,
  className,
}: {
  favorite: boolean;
  onFavoriteChange: (value: boolean) => void;
  /** Omit both to hide the verified chip (widgets carry no badge). */
  verified?: boolean;
  onVerifiedChange?: (value: boolean) => void;
  className?: string;
}) {
  const { t } = useTranslation('governance');

  return (
    <div className={cn('flex flex-wrap items-center gap-2', className)}>
      <FilterChip
        active={favorite}
        onClick={() => onFavoriteChange(!favorite)}
        icon={Star}
        label={t('filters.favorites')}
      />
      {onVerifiedChange && (
        <FilterChip
          active={Boolean(verified)}
          onClick={() => onVerifiedChange(!verified)}
          icon={BadgeCheck}
          label={t('filters.verified')}
        />
      )}
    </div>
  );
}
