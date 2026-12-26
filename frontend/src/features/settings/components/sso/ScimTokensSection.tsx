/**
 * SCIM provisioning credentials.
 *
 * The secret is shown EXACTLY ONCE, in local state that dies with the dialog.
 * It is never written to the query cache — a cached credential is a credential
 * waiting to be read out of a devtools panel — and the list only ever carries
 * the prefix, because the server only ever stored a hash.
 *
 * ROTATION is deliberately "mint a second one, then revoke the first" rather
 * than a single "rotate" button: the overlap is what lets an admin move Okta
 * onto the new token without a window where provisioning is broken.
 */
import { Check, Copy, KeyRound, Plus, ShieldOff } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { ApiError } from '@/lib/http';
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useMintScimToken, useRevokeScimToken, useScimTokens } from '../../sso/queries';
import type { ScimToken } from '../../sso/types';

function formatDate(iso: string | null, locale: string): string {
  if (!iso) return '—';
  try {
    return new Date(iso).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' });
  } catch {
    return iso;
  }
}

export function ScimTokensSection({ baseUrl, enabled }: { baseUrl: string; enabled: boolean }) {
  const { t, i18n } = useTranslation('settings');
  const { t: tErrors } = useTranslation('errors');

  const tokens = useScimTokens(enabled);
  const mint = useMintScimToken();
  const revoke = useRevokeScimToken();

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [secret, setSecret] = useState<string | null>(null);
  const [revoking, setRevoking] = useState<ScimToken | null>(null);

  const url = useCopy();
  const reveal = useCopy();

  const failure = (error: unknown) =>
    toast.error(
      error instanceof ApiError
        ? tErrors(error.code, { defaultValue: tErrors('http.unexpected') })
        : tErrors('http.unexpected'),
    );

  const create = () => {
    mint.mutate(name.trim(), {
      onSuccess: (created) => {
        setSecret(created.token);
        setName('');
        setCreateOpen(false);
      },
      onError: failure,
    });
  };

  const live = (tokens.data ?? []).filter((token) => token.revokedAt === null);

  return (
    <div className="flex flex-col gap-3">
      <div>
        <h3 className="text-sm font-semibold">{t('sso.scim.title')}</h3>
        <p className="text-xs text-muted-foreground">{t('sso.scim.subtitle')}</p>
      </div>

      <div className="flex flex-col gap-1.5">
        <span className="text-xs font-medium text-muted-foreground">{t('sso.scim.baseUrl')}</span>
        <div className="flex items-center gap-2">
          <Input
            readOnly
            aria-label={t('sso.scim.baseUrl')}
            className="h-8 font-mono text-[11px]"
            value={baseUrl}
            onFocus={(event) => event.currentTarget.select()}
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-label={t('sso.copy', { field: t('sso.scim.baseUrl') })}
            onClick={() => void url.copy(baseUrl)}
          >
            {url.copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
          </Button>
        </div>
      </div>

      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-muted-foreground">{t('sso.scim.tokens')}</span>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" /> {t('sso.scim.newToken')}
        </Button>
      </div>

      {tokens.isPending && <Skeleton className="h-14" />}

      {tokens.data && live.length === 0 && (
        <p className="rounded-lg border border-dashed p-4 text-center text-xs text-muted-foreground">
          {t('sso.scim.empty')}
        </p>
      )}

      <ul className="flex flex-col gap-2">
        {live.map((token) => (
          <li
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
            <p className="text-[11px] text-muted-foreground">
              {t('sso.scim.lastUsed', { at: formatDate(token.lastUsedAt, i18n.language) })}
            </p>
            <Button variant="ghost" size="sm" onClick={() => setRevoking(token)}>
              <ShieldOff className="h-3.5 w-3.5" /> {t('sso.scim.revoke')}
            </Button>
          </li>
        ))}
      </ul>

      {/* ---- mint ---- */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('sso.scim.newToken')}</DialogTitle>
            <DialogDescription>{t('sso.scim.newTokenHint')}</DialogDescription>
          </DialogHeader>
          <DialogForm
            onSubmit={() => {
              if (name.trim() !== '' && !mint.isPending) void create();
            }}
          >
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="scim-token-name">{t('sso.scim.tokenName')}</Label>
              <Input
                id="scim-token-name"
                value={name}
                placeholder="Okta"
                onChange={(event) => setName(event.target.value)}
              />
            </div>
            <DialogFooter>
              <Button type="submit" disabled={name.trim() === '' || mint.isPending}>
                {mint.isPending ? t('sso.scim.minting') : t('sso.scim.mint')}
              </Button>
            </DialogFooter>
          </DialogForm>
        </DialogContent>
      </Dialog>

      {/* ---- the one and only reveal ---- */}
      <Dialog open={secret !== null} onOpenChange={(open) => !open && setSecret(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('sso.scim.revealTitle')}</DialogTitle>
            <DialogDescription>{t('sso.scim.revealHint')}</DialogDescription>
          </DialogHeader>
          <div className="flex items-center gap-2">
            <Input
              readOnly
              aria-label={t('sso.scim.revealTitle')}
              className="font-mono text-[11px]"
              value={secret ?? ''}
              onFocus={(event) => event.currentTarget.select()}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              aria-label={t('sso.copy', { field: t('sso.scim.revealTitle') })}
              onClick={() => void reveal.copy(secret ?? '')}
            >
              {reveal.copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
            </Button>
          </div>
          <DialogFooter>
            <Button type="button" onClick={() => setSecret(null)}>
              {t('sso.scim.revealDone')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* ---- revoke ---- */}
      <AlertDialog open={revoking !== null} onOpenChange={(open) => !open && setRevoking(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('sso.scim.revokeTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('sso.scim.revokeBody', { name: revoking?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (revoking) revoke.mutate(revoking.id, { onError: failure });
                setRevoking(null);
              }}
            >
              {t('sso.scim.revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
