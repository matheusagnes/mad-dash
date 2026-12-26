import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import type { McpConfig } from '../types';

/** The address that any program connects to by itself, with no secret to copy. */
export function McpAddress({ config }: { config: McpConfig }) {
  const { t } = useTranslation('settings');
  const { copied, copy } = useCopy();
  const command = `claude mcp add --transport http mad-dash ${config.url}`;
  return (
    <div className="flex flex-col gap-3 rounded-lg border bg-card p-4">
      <div className="flex flex-col gap-1.5">
        <label htmlFor="mcp-address" className="text-sm font-medium">
          {t('mcp.endpoint')}
        </label>
        <div className="flex items-center gap-2">
          <Input
            id="mcp-address"
            readOnly
            className="font-mono text-xs"
            value={config.url}
            onFocus={(e) => e.currentTarget.select()}
          />
          <Button
            variant="outline"
            size="sm"
            onClick={() => void copy(config.url)}
            aria-label={t('mcp.copy')}
          >
            {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
          </Button>
        </div>
        <p className="text-sm text-muted-foreground">
          {t('mcp.connectHint', { name: config.organization?.name ?? '—' })}
        </p>
      </div>
      <div className="flex flex-col gap-1.5">
        <label htmlFor="mcp-command" className="text-sm font-medium">
          {t('mcp.cli')}
        </label>
        <Input
          id="mcp-command"
          readOnly
          className="font-mono text-xs"
          value={command}
          onFocus={(e) => e.currentTarget.select()}
        />
      </div>
    </div>
  );
}
