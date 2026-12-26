import { AlertTriangle, CheckCircle2, Circle, Clock, Hand, History, Loader2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Badge } from '@/shared/ui/badge';
import type { LakeTableState } from '../types';

const LOOKS: Record<LakeTableState, { icon: typeof Clock; className: string }> = {
  ok: { icon: CheckCircle2, className: 'text-emerald-700 dark:text-emerald-400' },
  empty: { icon: Circle, className: 'text-muted-foreground' },
  running: { icon: Loader2, className: 'text-sky-700 dark:text-sky-400' },
  held: { icon: Hand, className: 'text-amber-700 dark:text-amber-400' },
  late: { icon: Clock, className: 'text-amber-700 dark:text-amber-400' },
  kept: { icon: History, className: 'text-amber-700 dark:text-amber-400' },
  failed: { icon: AlertTriangle, className: 'text-destructive' },
};

export function StateBadge({ state }: { state: LakeTableState }) {
  const { t } = useTranslation('lake');
  const { icon: Icon, className } = LOOKS[state];
  return (
    <Badge variant="outline" className={cn('gap-1 whitespace-nowrap', className)}>
      <Icon
        aria-hidden
        className={cn('h-3 w-3', state === 'running' && 'motion-safe:animate-spin')}
      />
      {t(`states.${state}`)}
    </Badge>
  );
}
