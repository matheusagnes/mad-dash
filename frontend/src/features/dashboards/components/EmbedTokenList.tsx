/** The tokens that still work, and taking one back. */
import { ShieldOff } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import type { useEmbedTokens, useRevokeEmbedToken } from '../queries';
import type { EmbedTokenSummary } from '../types';

interface Props {
  tokens: ReturnType<typeof useEmbedTokens>;
  revoke: ReturnType<typeof useRevokeEmbedToken>;
  /** What else to say of each one. */
  badges?: (token: EmbedTokenSummary) => ReactNode;
}

export function EmbedTokenList({ tokens, revoke, badges }: Props) {
  const { t, i18n } = useTranslation('dash');
  const { data, isPending, isError, refetch } = tokens;

  const fmtDate = (iso: string | null) =>
    iso
      ? new Date(iso).toLocaleString(i18n.language, { dateStyle: 'short', timeStyle: 'short' })
      : '—';

  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium">{t('embedModal.tokensTitle')}</p>
      {isPending && <p className="text-xs text-muted-foreground">{t('common:loading')}</p>}
      {isError && (
        <div role="alert" className="flex items-center gap-2 text-xs">
          <span>{t('embedModal.tokensFailed')}</span>
          <Button size="sm" variant="outline" className="h-7" onClick={() => void refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {data?.length === 0 && (
        <p className="text-xs text-muted-foreground">{t('embedModal.tokensEmpty')}</p>
      )}
      {data && data.length > 0 && (
        <ul className="divide-y rounded-md border">
          {data.map((token) => (
            <li
              key={token.jti}
              className="flex flex-wrap items-center gap-x-2 gap-y-1 px-2 py-1.5 text-xs"
            >
              <span className="font-mono text-muted-foreground">{token.jti.slice(0, 10)}…</span>
              {token.subject && <span className="max-w-48 truncate">{token.subject}</span>}
              {token.customer && <TokenBadge>{token.customer.name}</TokenBadge>}
              {badges?.(token)}
              <span className="ml-auto flex shrink-0 items-center gap-2">
                <span className="text-[10px] text-muted-foreground">
                  {t('embedModal.expires', { date: fmtDate(token.expiresAt) })}
                </span>
                <button
                  type="button"
                  aria-label={t('embedModal.revoke', { jti: token.jti })}
                  className="grid h-6 w-6 shrink-0 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-destructive"
                  disabled={revoke.isPending}
                  onClick={() =>
                    revoke.mutate(token.jti, {
                      onSuccess: () => toast.success(t('embedModal.revoked')),
                      onError: (error) =>
                        toast.error(errorText(error, t('embedModal.revokeError'))),
                    })
                  }
                >
                  <ShieldOff className="h-3.5 w-3.5" />
                </button>
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function TokenBadge({ children }: { children: ReactNode }) {
  return (
    <span className="max-w-40 shrink-0 truncate rounded border px-1 text-[10px] text-muted-foreground">
      {children}
    </span>
  );
}
