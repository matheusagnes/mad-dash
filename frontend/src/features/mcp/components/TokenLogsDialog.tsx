/**
 * What the agent actually did with this token.
 *
 * The answer to "the dashboard changed and nobody touched it" — every gateway
 * call is here, including the refused ones, which is where an over-tight
 * allowlist announces itself.
 */
import { useTranslation } from 'react-i18next';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { useMcpTokenLogs } from '../queries';
import type { McpToken } from '../types';

export function TokenLogsDialog({ token, onClose }: { token: McpToken | null; onClose: () => void }) {
  const { t, i18n } = useTranslation('settings');
  const logs = useMcpTokenLogs(token?.id ?? null);

  return (
    <Dialog open={token !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('mcp.logsTitle', { name: token?.name ?? '' })}</DialogTitle>
          <DialogDescription>{t('mcp.logsHint')}</DialogDescription>
        </DialogHeader>

        {logs.isPending && <Skeleton className="h-32" />}

        {logs.data?.length === 0 && (
          <p className="py-8 text-center text-sm text-muted-foreground">{t('mcp.logsEmpty')}</p>
        )}

        <div className="flex flex-col gap-1">
          {logs.data?.map((log) => (
            <div key={log.id} className="flex flex-wrap items-baseline gap-2 rounded border p-2 text-xs">
              <span
                className={
                  log.ok
                    ? 'font-mono font-semibold text-[var(--pos)]'
                    : 'font-mono font-semibold text-[var(--neg)]'
                }
              >
                {log.tool}
              </span>
              {log.errorCode && <span className="text-[var(--neg)]">{log.errorCode}</span>}
              <span className="text-muted-foreground">{log.durationMs ?? '—'} ms</span>
              <span className="ml-auto text-muted-foreground">
                {log.createdAt ? new Date(log.createdAt).toLocaleString(i18n.language) : '—'}
              </span>
              {log.args && (
                <code className="w-full truncate text-[10px] text-muted-foreground">{log.args}</code>
              )}
            </div>
          ))}
        </div>
      </DialogContent>
    </Dialog>
  );
}
