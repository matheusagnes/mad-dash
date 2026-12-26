/**
 * Settings › Integrations › MCP, for administrators: who may connect a program, what is connected,
 * and the tokens for the ones that cannot ask for access by themselves.
 *
 * The secret of a token is shown exactly once, in local state that dies with the dialog. It is never
 * in the query cache.
 */
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { useMcpConfig, useMcpTokens, useSaveMcpConfig } from '../queries';
import { CreateTokenDialog } from './CreateTokenDialog';
import { McpAddress } from './McpAddress';
import { TokenList } from './TokenList';

export function McpPanel() {
  const { t } = useTranslation('settings');
  const { isAdmin } = useCurrentRole();
  const config = useMcpConfig(isAdmin);
  const tokens = useMcpTokens(isAdmin);
  const save = useSaveMcpConfig();
  const [createOpen, setCreateOpen] = useState(false);

  if (!isAdmin) return null;
  const failed = config.isError || tokens.isError;

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold">{t('mcp.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('mcp.subtitle')}</p>
      </header>

      {failed && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {t('mcp.loadFailed')}
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              void config.refetch();
              void tokens.refetch();
            }}
          >
            {t('common:retry')}
          </Button>
        </div>
      )}
      {config.isPending && <Skeleton className="h-24" />}
      {config.data && (
        <>
          <McpAddress config={config.data} />
          <div className="flex items-start gap-3 rounded-lg border bg-card p-4">
            <div className="min-w-0 flex-1">
              <label htmlFor="mcp-everyone" className="text-sm font-medium">
                {t('mcp.everyone')}
              </label>
              <p id="mcp-everyone-hint" className="text-sm text-muted-foreground">
                {t('mcp.everyoneHint')}
              </p>
              {save.isError && (
                <p role="alert" className="text-sm text-destructive">
                  {t('mcp.saveFailed')}
                </p>
              )}
            </div>
            <Switch
              id="mcp-everyone"
              aria-describedby="mcp-everyone-hint"
              checked={config.data.everyone}
              disabled={save.isPending}
              onCheckedChange={(everyone) => save.mutate({ everyone })}
            />
          </div>
        </>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="text-sm font-semibold">{t('mcp.tokens')}</h3>
          <p className="text-sm text-muted-foreground">{t('mcp.tokensHint')}</p>
        </div>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" /> {t('mcp.newToken')}
        </Button>
      </div>
      {tokens.isPending && <Skeleton className="h-16" />}
      {tokens.data && <TokenList tokens={tokens.data} empty={t('mcp.empty')} />}

      <CreateTokenDialog open={createOpen} onOpenChange={setCreateOpen} />
    </section>
  );
}
