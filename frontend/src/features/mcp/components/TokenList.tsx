import { KeyRound, ScrollText, ShieldOff } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { useRevokeMcpToken } from '../queries';
import type { McpToken } from '../types';
import { TokenLogsDialog } from './TokenLogsDialog';

function formatDate(iso: string | null, locale: string): string {
  return iso
    ? new Date(iso).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' })
    : '—';
}

export function TokenList({ tokens, empty }: { tokens: McpToken[]; empty: string }) {
  const { t, i18n } = useTranslation('settings');
  const revoke = useRevokeMcpToken();
  const [logsFor, setLogsFor] = useState<McpToken | null>(null);
  const [revoking, setRevoking] = useState<McpToken | null>(null);

  const may = (token: McpToken) => {
    if (token.scopes)
      return token.scopes.map((scope) => t(`mcp.scopes.${scope}.short`)).join(' · ');
    return token.allowedTools === null
      ? t('mcp.defaultScope')
      : t('mcp.toolCount', { count: token.allowedTools.length });
  };

  return (
    <>
      {tokens.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {empty}
        </p>
      )}
      <ul className="flex flex-col gap-2">
        {tokens.map((token) => (
          <li
            key={token.id}
            className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-3"
          >
            <KeyRound className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">{token.name}</p>
              <p className="truncate text-xs text-muted-foreground">
                {token.scopes ? (
                  t('mcp.connectedBy', { name: token.createdBy ?? '—' })
                ) : (
                  <span className="font-mono">{token.tokenPrefix}…</span>
                )}
              </p>
            </div>
            <div className="text-xs text-muted-foreground">
              <p>{t('mcp.lastUsed', { at: formatDate(token.lastUsedAt, i18n.language) })}</p>
              <p>{may(token)}</p>
            </div>
            <div className="flex">
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('mcp.logsOf', { name: token.name })}
                onClick={() => setLogsFor(token)}
              >
                <ScrollText className="h-3.5 w-3.5" /> {t('mcp.logs')}
              </Button>
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('mcp.revokeOf', { name: token.name })}
                onClick={() => setRevoking(token)}
              >
                <ShieldOff className="h-3.5 w-3.5" /> {t('mcp.revoke')}
              </Button>
            </div>
          </li>
        ))}
      </ul>

      <TokenLogsDialog token={logsFor} onClose={() => setLogsFor(null)} />

      <AlertDialog open={revoking !== null} onOpenChange={(open) => !open && setRevoking(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t(revoking?.scopes ? 'mcp.disconnectTitle' : 'mcp.revokeTitle')}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(revoking?.scopes ? 'mcp.disconnectBody' : 'mcp.revokeBody', {
                name: revoking?.name ?? '',
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (revoking)
                  revoke.mutate(revoking.id, { onError: () => toast.error(t('mcp.revokeFailed')) });
                setRevoking(null);
              }}
            >
              {t('mcp.revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
