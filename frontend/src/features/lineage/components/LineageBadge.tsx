import { Network } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { cn } from '@/lib/cn';
import { useLineageCounts } from '../queries';
import { nodeId, type LineageCountType } from '../types';

/**
 * "Quem usa isto" — a calm count of everything downstream, on a card.
 *
 * It reads from ONE counts request per list page: every badge on the page
 * shares the same TanStack key, so a hundred cards still cost a single call.
 * Nothing is drawn while it loads and nothing is drawn at zero — a governance
 * hint must never turn a tidy card grid into a wall of "0".
 */
export function LineageBadge({
  type,
  ulid,
  className,
}: {
  type: LineageCountType;
  ulid: string;
  className?: string;
}) {
  const { t } = useTranslation('lineage');
  const query = useLineageCounts(type);
  const count = query.data?.[ulid] ?? 0;

  if (query.isPending || count === 0) return null;

  return (
    <Link
      to={`/linhagem?node=${encodeURIComponent(nodeId(type, ulid))}`}
      title={t('badge.tooltip')}
      className={cn(
        'inline-flex items-center gap-1 rounded-md border border-border px-1.5 py-0.5',
        'text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground',
        className,
      )}
    >
      <Network aria-hidden className="h-3 w-3" />
      <span>{t('badge.count', { count })}</span>
    </Link>
  );
}
