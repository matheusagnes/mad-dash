import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { Skeleton } from '@/shared/ui/skeleton';
import { useMcpConfig, useMcpTokens } from '../queries';
import { McpAddress } from './McpAddress';
import { TokenList } from './TokenList';

/** Settings › My account: the programs that act as the person. */
export function MyProgramsPanel() {
  const { t } = useTranslation('settings');
  const { isAdmin, isPending } = useCurrentRole();
  const config = useMcpConfig();
  const may = isAdmin || config.data?.everyone === true;
  const tokens = useMcpTokens(may);
  if (isPending || !config.data || !may) return null;

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="text-base font-semibold">{t('mcp.mine')}</h3>
        <p className="text-sm text-muted-foreground">{t('mcp.mineHint')}</p>
      </header>
      <McpAddress config={config.data} />
      {tokens.isPending && <Skeleton className="h-16" />}
      {tokens.isError && (
        <p role="alert" className="text-sm">
          {t('mcp.loadFailed')}
        </p>
      )}
      {tokens.data && (
        <TokenList tokens={tokens.data.filter((token) => token.mine)} empty={t('mcp.mineEmpty')} />
      )}
    </section>
  );
}
