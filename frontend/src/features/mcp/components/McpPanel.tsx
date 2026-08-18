/**
 * Settings › MCP — where a human wires Claude Code (or any MCP client) to this
 * organization.
 *
 * ADMIN ONLY, and the gate is a hard `return null` like UsagePanel's: minting a
 * token hands an outside process the ability to build, publish and share here,
 * so an editor should not even learn the section exists. The server refuses the
 * write the same way (`org.role:admin`), and the queries stay disabled until
 * the role is known so nobody fires a guaranteed 403.
 *
 * The secret is shown EXACTLY ONCE, in local state that dies with the dialog —
 * it is never written to the query cache, because a cached credential is a
 * credential waiting to be read out of a devtools panel.
 */
import { Check, Copy, KeyRound, Plus, ScrollText, ShieldOff } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { useCopy } from '@/lib/clipboard';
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
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { CreateTokenDialog } from './CreateTokenDialog';
import { TokenLogsDialog } from './TokenLogsDialog';
import { useMcpConfig, useMcpTokens, useRevokeMcpToken } from '../queries';
import type { McpToken } from '../types';

function formatDate(iso: string | null, locale: string): string {
  if (!iso) return '—';
  try {
    return new Date(iso).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' });
  } catch {
    return iso;
  }
}

export function McpPanel() {
  const { t, i18n } = useTranslation('settings');
  const { isAdmin, isPending: rolePending } = useCurrentRole();

  const configQuery = useMcpConfig(isAdmin);
  const tokensQuery = useMcpTokens(isAdmin);
  const revoke = useRevokeMcpToken();

  const [createOpen, setCreateOpen] = useState(false);
  const [logsFor, setLogsFor] = useState<McpToken | null>(null);
  const [revoking, setRevoking] = useState<McpToken | null>(null);

  const { copied, copy } = useCopy();

  if (rolePending || !isAdmin) return null;

  const url = configQuery.data?.url ?? '';
  // The whole point of the panel: a block the user pastes without editing.
  const snippet = JSON.stringify(
    {
      mcpServers: {
        'mad-dash': { type: 'http', url, headers: { Authorization: 'Bearer <SEU_TOKEN>' } },
      },
    },
    null,
    2,
  );
  const cli = `claude mcp add --transport http mad-dash ${url} --header "Authorization: Bearer <SEU_TOKEN>"`;

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold">{t('mcp.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('mcp.subtitle')}</p>
      </header>

      {configQuery.isPending ? (
        <Skeleton className="h-24" />
      ) : (
        <div className="flex flex-col gap-3 rounded-lg border bg-card p-4">
          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-medium text-muted-foreground">{t('mcp.endpoint')}</span>
            <div className="flex items-center gap-2">
              <Input
                readOnly
                className="h-8 font-mono text-[11px]"
                value={url}
                onFocus={(e) => e.currentTarget.select()}
              />
              <Button
                variant="outline"
                size="sm"
                onClick={() => void copy(url)}
                aria-label={t('mcp.copy')}
              >
                {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
              </Button>
            </div>
            <p className="text-[11px] text-muted-foreground">
              {t('mcp.orgHint', { name: configQuery.data?.organization?.name ?? '—' })}
            </p>
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-medium text-muted-foreground">{t('mcp.cli')}</span>
            <textarea
              readOnly
              aria-label={t('mcp.cli')}
              className="h-16 w-full resize-none rounded-md border bg-secondary/30 p-2 font-mono text-[10px]"
              value={cli}
              onFocus={(e) => e.currentTarget.select()}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-medium text-muted-foreground">{t('mcp.snippet')}</span>
            <textarea
              readOnly
              aria-label={t('mcp.snippet')}
              className="h-32 w-full resize-none rounded-md border bg-secondary/30 p-2 font-mono text-[10px]"
              value={snippet}
              onFocus={(e) => e.currentTarget.select()}
            />
          </div>
        </div>
      )}

      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('mcp.tokens')}</h3>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" /> {t('mcp.newToken')}
        </Button>
      </div>

      {tokensQuery.isPending && <Skeleton className="h-16" />}

      {tokensQuery.data?.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('mcp.empty')}
        </p>
      )}

      <div className="flex flex-col gap-2">
        {tokensQuery.data?.map((token) => (
          <div
            key={token.id}
            className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-3"
          >
            <KeyRound className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">{token.name}</p>
              <p className="truncate font-mono text-[11px] text-muted-foreground">
                {token.tokenPrefix}…
              </p>
            </div>
            <div className="text-[11px] text-muted-foreground">
              <p>{t('mcp.lastUsed', { at: formatDate(token.lastUsedAt, i18n.language) })}</p>
              <p>
                {token.allowedTools === null
                  ? t('mcp.defaultScope')
                  : t('mcp.toolCount', { count: token.allowedTools.length })}
              </p>
            </div>
            <Button variant="ghost" size="sm" onClick={() => setLogsFor(token)}>
              <ScrollText className="h-3.5 w-3.5" /> {t('mcp.logs')}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => setRevoking(token)}>
              <ShieldOff className="h-3.5 w-3.5" /> {t('mcp.revoke')}
            </Button>
          </div>
        ))}
      </div>

      <CreateTokenDialog open={createOpen} onOpenChange={setCreateOpen} />
      <TokenLogsDialog token={logsFor} onClose={() => setLogsFor(null)} />

      <AlertDialog open={revoking !== null} onOpenChange={(open) => !open && setRevoking(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('mcp.revokeTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('mcp.revokeBody', { name: revoking?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (revoking) revoke.mutate(revoking.id);
                setRevoking(null);
              }}
            >
              {t('mcp.revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
