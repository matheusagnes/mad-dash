/**
 * Settings › Notificações — the organization's delivery destinations.
 *
 * Visible to EVERY member, unlike the MCP and Usage panels: an editor building
 * a subscription has to know which channels exist (the picker offers them), and
 * the list carries no secret — only a redacted summary. Writing, deleting and
 * test-sending are admin-only, mirroring the server's `org.role:admin`, so a
 * non-admin gets the same list with the controls gone and one line saying why.
 *
 * "Enviar teste" is the reason this screen exists. A webhook that was typed
 * wrong fails silently at 09:00 on a Monday, weeks later; the button performs a
 * REAL delivery and reports the outcome INLINE next to that channel — a toast
 * would be gone before the reader finished the error. The health line does the
 * same job over time: a channel that stopped working says so on the row.
 *
 * The generated signing secret is shown EXACTLY ONCE, in local state that dies
 * with the panel — it is never written to the query cache, because a cached
 * credential is a credential waiting to be read out of a devtools panel.
 */
import {
  BellRing,
  Check,
  CircleCheck,
  Copy,
  Pencil,
  Plus,
  Send,
  TriangleAlert,
  Trash2,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { errorText } from '@/lib/error-text';
import { useCurrentRole } from '@/features/organizations/queries';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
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
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { toast } from '@/shared/ui/sonner';
import { CHANNEL_ICONS } from './ChannelPicker';
import { ChannelForm } from './ChannelForm';
import { WhatsAppSetup } from './WhatsAppSetup';
import { useChannels, useDeleteChannel, useTestChannel, useUpdateChannel } from '../queries';
import type { NotificationChannel } from '../types';

interface TestOutcome {
  ok: boolean;
  error: string | null;
}

export function ChannelsPanel() {
  const { t, i18n } = useTranslation('channels');
  const { t: tHelp } = useTranslation('help');
  const { t: tOnboarding } = useTranslation('onboarding');
  const { can } = useCurrentRole();
  const allowed = can('deliveries');

  const query = useChannels();
  const updateMutation = useUpdateChannel();
  const deleteMutation = useDeleteChannel();
  const testMutation = useTestChannel();

  /** `null` = closed, `'new'` = create form, otherwise the ulid being edited. */
  const [editing, setEditing] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<NotificationChannel | null>(null);
  const [outcomes, setOutcomes] = useState<Record<string, TestOutcome>>({});
  const [testing, setTesting] = useState<string | null>(null);
  const [secret, setSecret] = useState<string | null>(null);

  const { copied, copy } = useCopy();

  const channels = query.data ?? [];

  // The empty state carries the create CTA itself; the footer button stands
  // down while it is on screen so the panel never shows "Novo canal" twice.
  const emptyShown = query.isSuccess && channels.length === 0 && editing === null;

  const fmt = (iso: string | null) =>
    iso
      ? new Date(iso).toLocaleString(i18n.language, { dateStyle: 'short', timeStyle: 'short' })
      : '—';

  const health = (channel: NotificationChannel) => {
    if (channel.lastError !== null) {
      return t('health.failed', { date: fmt(channel.lastErrorAt), error: channel.lastError });
    }
    return channel.lastDeliveryAt === null
      ? t('health.never')
      : t('health.last', { date: fmt(channel.lastDeliveryAt) });
  };

  const runTest = (channel: NotificationChannel) => {
    setTesting(channel.ulid);
    testMutation.mutate(channel.ulid, {
      onSuccess: (result) => {
        setOutcomes((current) => ({
          ...current,
          [channel.ulid]: { ok: result.ok, error: result.error },
        }));
      },
      onError: (error) => {
        setOutcomes((current) => ({
          ...current,
          [channel.ulid]: {
            ok: false,
            error: errorText(error, t('saveFailed')),
          },
        }));
      },
      onSettled: () => setTesting(null),
    });
  };

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>

      {secret !== null && (
        <div
          role="alert"
          className="flex flex-col gap-2 rounded-lg border border-amber-500/50 bg-amber-500/10 p-3"
        >
          <p className="text-xs font-medium">{t('secretOnce')}</p>
          <div className="flex items-center gap-2">
            <Input
              readOnly
              aria-label={t('secretLabel')}
              className="h-8 font-mono text-[11px]"
              value={secret}
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button
              variant="outline"
              size="sm"
              aria-label={t('secretCopy')}
              onClick={() => void copy(secret)}
            >
              {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
            </Button>
          </div>
          <Button variant="ghost" size="sm" className="self-end" onClick={() => setSecret(null)}>
            {t('common:close')}
          </Button>
        </div>
      )}

      {query.isPending && <Skeleton className="h-20" />}

      {query.isError && <p className="text-sm text-destructive">{t('loadFailed')}</p>}

      {emptyShown && (
        <EmptyState
          icon={BellRing}
          title={t('empty.title')}
          description={t('empty.description')}
          hint={tHelp('empty.channels.hint')}
          // A non-admin cannot create one, so they get the explanation without
          // a button that would only 403 — the same rule the footer follows.
          action={
            allowed ? (
              <Button onClick={() => setEditing('new')}>
                <Plus className="h-4 w-4" /> {t('new')}
              </Button>
            ) : undefined
          }
          secondaryAction={
            <Button variant="ghost" asChild>
              <Link to="/getting-started">{tOnboarding('nav')}</Link>
            </Button>
          }
        />
      )}

      <div className="flex flex-col gap-2">
        {channels.map((channel) => {
          const Icon = CHANNEL_ICONS[channel.type];
          const outcome = outcomes[channel.ulid];

          return (
            <div key={channel.ulid} className="flex flex-col gap-2 rounded-lg border bg-card p-3">
              <div className="flex flex-wrap items-center gap-3">
                <Icon className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <div className="min-w-48 flex-1">
                  <p className="truncate text-sm font-medium">
                    {channel.name}{' '}
                    <span className="text-[11px] font-normal text-muted-foreground">
                      {t(`type.${channel.type}`)}
                    </span>
                  </p>
                  <p className="truncate font-mono text-[11px] text-muted-foreground">
                    {channel.summary}
                  </p>
                  <p className="break-words text-[11px] text-muted-foreground">{health(channel)}</p>
                </div>

                {allowed && (
                  <>
                    <Switch
                      aria-label={t('toggle', { name: channel.name })}
                      checked={channel.enabled}
                      onCheckedChange={(enabled) =>
                        updateMutation.mutate({ ulid: channel.ulid, payload: { enabled } })
                      }
                    />
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={testing === channel.ulid}
                      onClick={() => runTest(channel)}
                    >
                      <Send className="h-3.5 w-3.5" />{' '}
                      {testing === channel.ulid ? t('testing') : t('test')}
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('edit', { name: channel.name })}
                      onClick={() => setEditing(channel.ulid)}
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('delete', { name: channel.name })}
                      onClick={() => setDeleting(channel)}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </>
                )}
              </div>

              {outcome && (
                <p
                  role="status"
                  className={`flex items-center gap-1.5 text-[11px] ${
                    outcome.ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'
                  }`}
                >
                  {outcome.ok ? (
                    <CircleCheck className="h-3.5 w-3.5" aria-hidden="true" />
                  ) : (
                    <TriangleAlert className="h-3.5 w-3.5" aria-hidden="true" />
                  )}
                  {outcome.ok ? t('testOk') : t('testFailed', { error: outcome.error ?? '' })}
                </p>
              )}

              {allowed && channel.type === 'whatsapp' && editing !== channel.ulid && (
                <WhatsAppSetup ulid={channel.ulid} />
              )}

              {editing === channel.ulid && (
                <ChannelForm
                  channel={channel}
                  onSaved={(created) => {
                    setEditing(null);
                    if (created !== undefined) setSecret(created);
                    toast.success(t('saved'));
                  }}
                  onCancel={() => setEditing(null)}
                />
              )}
            </div>
          );
        })}
      </div>

      {editing === 'new' && (
        <ChannelForm
          channel={null}
          onSaved={(created) => {
            setEditing(null);
            if (created !== undefined) setSecret(created);
            toast.success(t('saved'));
          }}
          onCancel={() => setEditing(null)}
        />
      )}

      {allowed ? (
        editing === null &&
        !emptyShown && (
          <Button
            variant="outline"
            size="sm"
            className="self-start"
            onClick={() => setEditing('new')}
          >
            <Plus className="h-3.5 w-3.5" /> {t('new')}
          </Button>
        )
      ) : (
        <p className="text-xs text-muted-foreground">{t('readOnly')}</p>
      )}

      <AlertDialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('deleteBody', { name: deleting?.name ?? '' })}
            </AlertDialogDescription>
            {/* A channel's URL is a credential the product never shows back,
                so an accidental delete would otherwise cost a rotation. */}
            <TrashNotice />
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (deleting) {
                  deleteMutation.mutate(deleting.ulid, {
                    onSuccess: () => toast.success(t('deleted')),
                  });
                }
                setDeleting(null);
              }}
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
