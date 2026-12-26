// "Link público" — the studio half of the public channel, living inside the
// share modal because that is where a user goes to answer "who can see this".
//
// Three states, and the warning is the point of the middle one: unlike the
// org-share toggle above it, this hands out a URL that needs no account at
// all, so the copy sits under an explicit "anyone with the link sees the
// published version" line rather than behind a tooltip.
//
// Creating requires a published version (the public channel serves nothing
// else), so the button is disabled with an explanation instead of letting the
// server answer 409 after the click. Revoking is destructive and terminal —
// the old URL dies and a new link would carry a different token — so it goes
// through a confirm.
import { Check, Copy, Download, Globe2, Loader2, Sparkles, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMayDownload } from '@/features/downloads/api';
import { ApiError, errorKey } from '@/lib/http';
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
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useCreatePublicLink, usePublicLink, useRevokePublicLink } from '../queries';

interface Props {
  dashboardUlid: string;
  /** A public link can only exist for a dashboard that has a published version. */
  published: boolean;
}

export function PublicLinkSection({ dashboardUlid, published }: Props) {
  const { t } = useTranslation('dash');
  const { t: tErrors } = useTranslation('errors');
  const { t: tAi } = useTranslation('embedAssistant');

  const linkQuery = usePublicLink(dashboardUlid, true);
  const createMutation = useCreatePublicLink(dashboardUlid);
  const revokeMutation = useRevokePublicLink(dashboardUlid);

  const [copied, setCopied] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  // Chosen BEFORE the link exists; once it does, the server value is the truth.
  const [aiDraft, setAiDraft] = useState(false);

  const mayDownload = useMayDownload();
  const [downloadsDraft, setDownloadsDraft] = useState(true);

  const link = linkQuery.data ?? null;
  const busy = createMutation.isPending || revokeMutation.isPending;
  const ai = link !== null ? link.ai === true : aiDraft;
  const downloads = link !== null ? link.downloads !== false : downloadsDraft && mayDownload;

  const fail = (error: unknown) =>
    toast.error(
      error instanceof ApiError
        ? tErrors(errorKey(error), { defaultValue: t('publicLink.error') })
        : t('publicLink.error'),
    );

  const copy = async () => {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link.url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error(t('publicLink.copyFailed'));
    }
  };

  /**
   * Flipping the switch on a LIVE link re-posts it: the endpoint keeps the
   * token and only updates the flag, so the URL already handed out survives.
   */
  const toggleAi = (next: boolean) => {
    setAiDraft(next);
    if (link !== null) createMutation.mutate({ ai: next }, { onError: fail });
  };

  const toggleDownloads = (next: boolean) => {
    setDownloadsDraft(next);
    if (link !== null) createMutation.mutate({ downloads: next }, { onError: fail });
  };

  const downloadsToggle = (
    <div className="space-y-1 rounded-md border p-2">
      <div className="flex items-center gap-2">
        <Download aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
        <p className="flex-1 text-xs font-medium">{t('publicLink.downloads')}</p>
        <Switch
          aria-label={t('publicLink.downloads')}
          checked={downloads}
          // Who may not download cannot let others, but may turn it off.
          disabled={busy || (!mayDownload && !downloads)}
          onCheckedChange={toggleDownloads}
        />
      </div>
      <p className="text-[10px] text-muted-foreground">
        {t(mayDownload ? 'publicLink.downloadsHint' : 'publicLink.downloadsDenied')}
      </p>
    </div>
  );

  const assistantToggle = (
    <div className="space-y-1 rounded-md border p-2">
      <div className="flex items-center gap-2">
        <Sparkles aria-hidden className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
        <p className="flex-1 text-xs font-medium">{tAi('publicLink.toggle')}</p>
        <Switch
          aria-label={tAi('publicLink.toggle')}
          checked={ai}
          disabled={busy}
          onCheckedChange={toggleAi}
        />
      </div>
      <p className="text-[10px] text-muted-foreground">{tAi('publicLink.hint')}</p>
      {ai && (
        <p className="text-[10px] font-medium text-amber-600 dark:text-amber-500">
          {tAi('publicLink.warning')}
        </p>
      )}
    </div>
  );

  return (
    <div className="space-y-1.5 rounded-md border p-3">
      <div className="flex items-center gap-2">
        <Globe2 aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
        <p className="text-xs font-medium">{t('publicLink.title')}</p>
      </div>
      <p className="text-[10px] text-muted-foreground">{t('publicLink.hint')}</p>

      {linkQuery.isPending && <Skeleton className="h-8" aria-hidden />}

      {!linkQuery.isPending && link === null && (
        <div className="space-y-2 pt-1">
          {downloadsToggle}
          {assistantToggle}
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="outline"
              className="h-8"
              disabled={!published || busy}
              onClick={() => createMutation.mutate({ ai: aiDraft, downloads }, { onError: fail })}
            >
              {createMutation.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              {t('publicLink.create')}
            </Button>
            {!published && (
              <span className="text-[10px] text-muted-foreground">
                {t('publicLink.needsPublish')}
              </span>
            )}
          </div>
        </div>
      )}

      {link !== null && (
        <div className="space-y-1.5 pt-1">
          <div className="flex items-center gap-1">
            <Input
              readOnly
              aria-label={t('publicLink.urlLabel')}
              className="h-8 font-mono text-[11px]"
              value={link.url}
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button
              variant="outline"
              size="sm"
              className="h-8 shrink-0"
              onClick={() => void copy()}
            >
              {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
              {copied ? t('publicLink.copied') : t('publicLink.copy')}
            </Button>
          </div>
          <p className="text-[10px] font-medium text-amber-600 dark:text-amber-500">
            {t('publicLink.warning')}
          </p>
          {downloadsToggle}
          {assistantToggle}
          <Button
            variant="ghost"
            size="sm"
            className="h-7 text-destructive hover:text-destructive"
            disabled={busy}
            onClick={() => setConfirmOpen(true)}
          >
            <Trash2 className="h-3.5 w-3.5" />
            {t('publicLink.revoke')}
          </Button>
        </div>
      )}

      <AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('publicLink.revokeConfirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('publicLink.revokeConfirm.description')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() =>
                revokeMutation.mutate(undefined, {
                  onSuccess: () => toast.success(t('publicLink.revoked')),
                  onError: fail,
                })
              }
            >
              {t('publicLink.revoke')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
