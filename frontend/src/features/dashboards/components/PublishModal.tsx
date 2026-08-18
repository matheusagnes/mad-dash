// Publish confirmation: optional release note (≤140 chars) + the read-only
// change list, then POST /dashboards/{ulid}/publish. The server dedups
// byte-identical snapshots — meta.deduped surfaces as the "nothing changed"
// toast variant instead of a fake new version.
import { Loader2, Rocket } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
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
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import type { ChangesState, DashboardChange } from '../lib/diff';
import { usePublishDashboard } from '../queries';
import { ChangeList } from './ChangeList';

const NOTES_MAX = 140;

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboardUlid: string;
  /** No published version yet — v1 will be created. */
  firstVersion: boolean;
  changes: DashboardChange[];
  /** Whether `changes` is an answer yet — see ChangesState. */
  changesState?: ChangesState;
  names: Record<string, string>;
}

export function PublishModal({
  open,
  onOpenChange,
  dashboardUlid,
  firstVersion,
  changes,
  changesState = 'ready',
  names,
}: Props) {
  const { t } = useTranslation('dash');
  const [notes, setNotes] = useState('');
  const mutation = usePublishDashboard(dashboardUlid);

  const close = (nextOpen: boolean) => {
    if (!nextOpen) setNotes('');
    onOpenChange(nextOpen);
  };

  const publish = () => {
    mutation.mutate(notes.trim() || undefined, {
      onSuccess: ({ version, deduped }) => {
        if (deduped) toast.info(t('publishModal.deduped'));
        else toast.success(t('publishModal.success', { version: version.version }));
        close(false);
      },
      onError: (error) => {
        toast.error(error instanceof Error ? error.message : t('publishModal.error'));
      },
    });
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('publishModal.title')}</DialogTitle>
          <DialogDescription>{t('publishModal.description')}</DialogDescription>
        </DialogHeader>

        <div className="space-y-1.5">
          <div className="flex items-baseline justify-between">
            <Label htmlFor="publish-notes">{t('publishModal.notesLabel')}</Label>
            <span className="text-[10px] tabular-nums text-muted-foreground">
              {notes.length}/{NOTES_MAX}
            </span>
          </div>
          <Input
            id="publish-notes"
            maxLength={NOTES_MAX}
            placeholder={t('publishModal.notesPlaceholder')}
            value={notes}
            onChange={(e) => setNotes(e.target.value.slice(0, NOTES_MAX))}
          />
        </div>

        <div className="rounded-md border bg-secondary/30 px-3 py-2">
          <p className="mb-1 text-xs font-medium text-muted-foreground">
            {firstVersion ? t('publishModal.firstVersion') : t('publishModal.changesTitle')}
          </p>
          <div className="max-h-48 overflow-y-auto">
            {/* Never claim "no changes" before the published side answered. */}
            {changesState === 'ready' ? (
              <ChangeList changes={changes} names={names} />
            ) : (
              <p className="py-2 text-sm text-muted-foreground">
                {t(
                  changesState === 'pending'
                    ? 'publishBar.diffPending'
                    : 'publishBar.diffUnavailable',
                )}
              </p>
            )}
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => close(false)} disabled={mutation.isPending}>
            {t('common:cancel')}
          </Button>
          <Button onClick={publish} disabled={mutation.isPending}>
            {mutation.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Rocket className="h-4 w-4" />
            )}
            {t('publish')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
