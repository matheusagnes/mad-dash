/**
 * The badge that answers "which of these four dashboards called Vendas is the
 * real one".
 *
 * TWO STATES, and the second is the reason the feature is worth building:
 *  - `verified` — reviewed, and nothing has changed since;
 *  - `stale`    — reviewed once, then the content moved. The badge does not
 *    quietly vanish; it says "verificado em 12/03, alterado desde então", which
 *    is strictly more useful than both a missing badge and a lying one.
 *
 * It EXPLAINS ITSELF ON TAP: a Popover, not a hover tooltip, because a tooltip
 * does not exist on a phone and this is exactly the control a newcomer wants to
 * interrogate. Opening it loads the audit trail — who verified it, when, and
 * every time it expired since.
 */
import { BadgeCheck, Clock3, ShieldAlert } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useReach } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { useVerificationDetail } from '../queries';
import type { GovernanceSubject, Verification, VerificationEvent } from '../types';

function useDateFormat() {
  const { i18n } = useTranslation();

  return (value: string | null | undefined) =>
    value
      ? new Date(value).toLocaleDateString(i18n.language, { day: '2-digit', month: '2-digit' })
      : '';
}

/** The one-line explanation, in the state's own words. */
export function verificationSummary(
  verification: Verification,
  t: (key: string, options?: Record<string, unknown>) => string,
  formatDate: (value: string | null | undefined) => string,
): string {
  const date = formatDate(verification.verifiedAt);

  if (verification.state === 'stale') {
    return verification.reason
      ? t(`verified.staleBecause.${verification.reason}`, { date })
      : t('verified.stale', { date });
  }

  return verification.verifiedBy
    ? t('verified.byOn', { name: verification.verifiedBy, date })
    : t('verified.on', { date });
}

export function VerifiedBadge({
  type,
  ulid,
  verification,
  className,
}: {
  type: GovernanceSubject;
  ulid: string;
  verification: Verification | null | undefined;
  className?: string;
}) {
  const { t } = useTranslation('governance');
  const formatDate = useDateFormat();
  const [open, setOpen] = useState(false);
  const { isClosed } = useReach();
  const detail = useVerificationDetail(type, ulid, open && !isClosed);

  if (!verification) return null;

  const stale = verification.state === 'stale';
  const Icon = stale ? ShieldAlert : BadgeCheck;
  const events = detail.data?.events ?? [];

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          onClick={(event) => event.stopPropagation()}
          aria-label={t(stale ? 'verified.staleLabel' : 'verified.label')}
          className={cn(
            'relative z-10 inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium',
            stale
              ? 'bg-amber-500/10 text-amber-600 dark:text-amber-400'
              : 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
            className,
          )}
        >
          <Icon aria-hidden className="h-3 w-3" />
          {t(stale ? 'verified.staleShort' : 'verified.short')}
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 text-sm">
        <p className="font-medium">{t(stale ? 'verified.staleTitle' : 'verified.title')}</p>
        <p className="mt-1 text-xs text-muted-foreground">
          {verificationSummary(verification, t, formatDate)}
        </p>
        {verification.note && (
          <p className="mt-2 rounded-md bg-muted px-2 py-1.5 text-xs">{verification.note}</p>
        )}

        <p className="mt-3 text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
          {t('verified.history')}
        </p>
        {detail.isPending ? (
          <p className="mt-1 text-xs text-muted-foreground">{t('common:loading')}</p>
        ) : events.length === 0 ? (
          <p className="mt-1 text-xs text-muted-foreground">{t('verified.historyEmpty')}</p>
        ) : (
          <ul className="mt-1 flex flex-col gap-1">
            {events.slice(0, 5).map((event: VerificationEvent, index) => (
              <li
                key={`${event.action}-${event.occurredAt}-${index}`}
                className="flex items-start gap-1.5 text-xs text-muted-foreground"
              >
                <Clock3 aria-hidden className="mt-0.5 h-3 w-3 shrink-0" />
                <span>
                  {t(`verified.events.${event.action}`, {
                    name: event.actor ?? t('verified.system'),
                    date: formatDate(event.occurredAt),
                  })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </PopoverContent>
    </Popover>
  );
}
