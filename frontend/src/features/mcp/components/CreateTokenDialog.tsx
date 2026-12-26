/**
 * Mint a gateway token, then show its secret ONCE.
 *
 * The secret lives in local state and nowhere else — not in the query cache,
 * not in the token list, not on the server after hashing. Closing the dialog
 * destroys it, which is why the reveal step blocks with an explicit
 * acknowledgement instead of a passive toast.
 *
 * The allowlist starts at the server's default set (everything non-destructive)
 * so the common case is one click, and a delete tool is something you have to
 * reach for deliberately.
 */
import { AlertTriangle, Check, Copy } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useCreateMcpToken, useMcpToolCatalog } from '../queries';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function CreateTokenDialog({ open, onOpenChange }: Props) {
  const { t } = useTranslation('settings');
  const catalog = useMcpToolCatalog(open);
  const create = useCreateMcpToken();
  const { copied, copy } = useCopy();

  const [name, setName] = useState('');
  // null = "untouched", which DERIVES the server's default set rather than
  // copying it in an effect — the catalog may still be loading on first render.
  const [allowed, setAllowed] = useState<string[] | null>(null);
  const [secret, setSecret] = useState<string | null>(null);

  const selected = allowed ?? catalog.data?.defaultAllowed ?? [];

  const reset = () => {
    setName('');
    setAllowed(null);
    setSecret(null);
    create.reset();
  };

  const close = () => {
    reset();
    onOpenChange(false);
  };

  const toggle = (tool: string, on: boolean) =>
    setAllowed(on ? [...selected, tool] : selected.filter((n) => n !== tool));

  const submit = () => {
    create.mutate(
      { name: name.trim(), allowedTools: selected },
      { onSuccess: (token) => setSecret(token.token) },
    );
  };

  return (
    <Dialog open={open} onOpenChange={(next) => (next ? onOpenChange(true) : close())}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{secret === null ? t('mcp.newToken') : t('mcp.secretTitle')}</DialogTitle>
          <DialogDescription>
            {secret === null ? t('mcp.newTokenHint') : t('mcp.secretHint')}
          </DialogDescription>
        </DialogHeader>

        {secret !== null ? (
          <div className="flex flex-col gap-3">
            <div className="bg-[var(--warn)]/10 flex items-start gap-2 rounded-md border border-[var(--warn)] p-3 text-xs">
              <AlertTriangle
                className="mt-0.5 h-4 w-4 shrink-0 text-[var(--warn)]"
                aria-hidden="true"
              />
              <span>{t('mcp.secretWarning')}</span>
            </div>
            <div className="flex items-center gap-2">
              <Input
                readOnly
                aria-label={t('mcp.secretTitle')}
                className="h-8 font-mono text-[11px]"
                value={secret}
                onFocus={(e) => e.currentTarget.select()}
              />
              <Button variant="outline" size="sm" onClick={() => void copy(secret)}>
                {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
              </Button>
            </div>
            <Button onClick={close}>{t('mcp.secretDone')}</Button>
          </div>
        ) : (
          <DialogForm
            className="flex flex-col gap-4"
            onSubmit={() => {
              if (name.trim() !== '' && !create.isPending) submit();
            }}
          >
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="mcp-token-name">{t('mcp.tokenName')}</Label>
              <Input
                id="mcp-token-name"
                value={name}
                maxLength={80}
                placeholder={t('mcp.tokenNamePlaceholder')}
                onChange={(e) => setName(e.target.value)}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <Label>{t('mcp.allowedTools')}</Label>
              <p className="text-[11px] text-muted-foreground">{t('mcp.allowedToolsHint')}</p>
              <div className="flex max-h-64 flex-col gap-1 overflow-auto rounded-md border p-2">
                {catalog.data?.tools.map((tool) => (
                  <label key={tool.name} className="flex items-start gap-2 text-xs">
                    <Checkbox
                      className="mt-0.5"
                      checked={selected.includes(tool.name)}
                      aria-label={tool.name}
                      onCheckedChange={(checked) => toggle(tool.name, checked === true)}
                    />
                    <span className="min-w-0">
                      <span className="font-mono">{tool.name}</span>
                      {tool.destructive && (
                        <span className="bg-[var(--neg)]/15 ml-1 rounded px-1 text-[10px] font-semibold text-[var(--neg)]">
                          {t('mcp.destructive')}
                        </span>
                      )}
                      <span className="ml-1 text-muted-foreground">· {tool.minimumRole}</span>
                    </span>
                  </label>
                ))}
              </div>
            </div>

            {create.isError && (
              <p className="text-xs text-destructive">
                {errorText(create.error, t('mcp.createFailed'))}
              </p>
            )}

            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" onClick={close}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={name.trim() === '' || create.isPending}>
                {t('mcp.create')}
              </Button>
            </div>
          </DialogForm>
        )}
      </DialogContent>
    </Dialog>
  );
}
