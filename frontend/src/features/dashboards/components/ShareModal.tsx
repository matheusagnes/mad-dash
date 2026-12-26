// Share settings (GET/PUT /dashboards/{ulid}/share): private vs org-wide
// read access (org members shown as read-only recipients), the allowed
// origins list used by the embed CORS allowlist, and the PUBLIC LINK section
// (its own endpoints, applied immediately rather than on Save — see
// PublicLinkSection). Mount only while open.
// The form is an inner component mounted once the share document arrives, so
// its state seeds from props (no setState-in-effect).
import { Globe, Loader2, Lock, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useDashboardShare, useUpdateShare } from '../queries';
import type { DashboardShare } from '../types';
import { PublicLinkSection } from './PublicLinkSection';

/** Local vocabulary: the two states the radio group offers the reader. */
type ShareMode = 'private' | 'org';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboardUlid: string;
  /** The published one, which is all that a public link opens. */
  version?: number | null;
  perCustomer?: boolean;
}

function ShareForm({
  share,
  dashboardUlid,
  version,
  perCustomer,
  onClose,
}: {
  share: DashboardShare;
  dashboardUlid: string;
  version: number | null;
  perCustomer?: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation('dash');
  const updateMutation = useUpdateShare(dashboardUlid);

  const [mode, setMode] = useState<ShareMode>(share.orgShare === true ? 'org' : 'private');
  const [origins, setOrigins] = useState<string[]>(share.embedOrigins ?? []);
  const [originDraft, setOriginDraft] = useState('');

  const addOrigin = () => {
    const value = originDraft.trim().replace(/\/+$/, '');
    if (!value || origins.includes(value)) return;
    setOrigins((current) => [...current, value]);
    setOriginDraft('');
  };

  const save = () => {
    updateMutation.mutate(
      { orgShare: mode === 'org', embedOrigins: origins },
      {
        onSuccess: () => {
          toast.success(t('shareModal.saved'));
          onClose();
        },
        onError: (error) => {
          toast.error(errorText(error, t('shareModal.error')));
        },
      },
    );
  };

  const members = share.members ?? [];

  return (
    <>
      <div className="space-y-4">
        <div role="radiogroup" aria-label={t('shareModal.modeLabel')} className="grid gap-2">
          {(
            [
              {
                value: 'private' as ShareMode,
                icon: Lock,
                label: t('shareModal.modePrivate'),
                hint: t('shareModal.modePrivateHint'),
              },
              {
                value: 'org' as ShareMode,
                icon: Globe,
                label: t('shareModal.modeOrg'),
                hint: t('shareModal.modeOrgHint'),
              },
            ] as const
          ).map((option) => (
            <button
              key={option.value}
              type="button"
              role="radio"
              aria-checked={mode === option.value}
              className={cn(
                'flex items-start gap-2 rounded-lg border p-3 text-left transition-colors',
                mode === option.value ? 'border-primary bg-accent' : 'hover:border-primary/50',
              )}
              onClick={() => setMode(option.value)}
            >
              <option.icon className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
              <span>
                <span className="block text-sm font-medium">{option.label}</span>
                <span className="block text-xs text-muted-foreground">{option.hint}</span>
              </span>
            </button>
          ))}
        </div>

        {mode === 'org' && members.length > 0 && (
          <div className="rounded-md border bg-secondary/30 p-2">
            <p className="mb-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
              {t('shareModal.recipients')}
            </p>
            <ul className="max-h-32 space-y-0.5 overflow-y-auto">
              {members.map((member) => (
                <li key={member.ulid} className="flex items-baseline gap-2 text-xs">
                  <span className="font-medium">{member.name}</span>
                  <span className="truncate text-muted-foreground">{member.email}</span>
                  <span className="ml-auto shrink-0 rounded-full bg-secondary px-1.5 text-[10px] text-muted-foreground">
                    {member.role}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        )}

        <div className="space-y-1.5">
          <p className="text-xs font-medium">{t('shareModal.originsLabel')}</p>
          <p className="text-[10px] text-muted-foreground">{t('shareModal.originsHint')}</p>
          <div className="flex flex-wrap gap-1">
            {origins.map((origin) => (
              <span
                key={origin}
                className="flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 font-mono text-[10px] font-medium"
              >
                {origin}
                <button
                  type="button"
                  aria-label={t('shareModal.removeOrigin', { origin })}
                  onClick={() => setOrigins((current) => current.filter((o) => o !== origin))}
                >
                  <X className="h-2.5 w-2.5" />
                </button>
              </span>
            ))}
          </div>
          <div className="flex items-center gap-1">
            <Input
              aria-label={t('shareModal.originInput')}
              placeholder="https://app.example.com"
              className="h-8 text-xs"
              value={originDraft}
              onChange={(e) => setOriginDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  addOrigin();
                }
              }}
            />
            <Button variant="outline" size="sm" className="h-8" onClick={addOrigin}>
              {t('shareModal.addOrigin')}
            </Button>
          </div>
        </div>

        <PublicLinkSection
          dashboardUlid={dashboardUlid}
          version={version}
          perCustomer={perCustomer}
        />
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={onClose} disabled={updateMutation.isPending}>
          {t('common:cancel')}
        </Button>
        <Button onClick={save} disabled={updateMutation.isPending}>
          {updateMutation.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
          {t('common:save')}
        </Button>
      </DialogFooter>
    </>
  );
}

export function ShareModal({
  open,
  onOpenChange,
  dashboardUlid,
  version = null,
  perCustomer,
}: Props) {
  const { t } = useTranslation('dash');
  const shareQuery = useDashboardShare(dashboardUlid, open);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('shareModal.title')}</DialogTitle>
          <DialogDescription>{t('shareModal.description')}</DialogDescription>
        </DialogHeader>

        {shareQuery.isPending && <Skeleton className="h-32" />}
        {/* A failed read used to leave an empty dialog with a Save button —
            a form with nothing in it that would happily overwrite the real
            settings. Say what happened and offer the retry instead. */}
        {shareQuery.isError && (
          <div className="flex flex-col items-start gap-2 py-4">
            <p role="alert" className="text-sm text-muted-foreground">
              {t('shareModal.error')}
            </p>
            <Button variant="outline" size="sm" onClick={() => void shareQuery.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {shareQuery.data && (
          <ShareForm
            share={shareQuery.data}
            dashboardUlid={dashboardUlid}
            version={version}
            perCustomer={perCustomer}
            onClose={() => onOpenChange(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
