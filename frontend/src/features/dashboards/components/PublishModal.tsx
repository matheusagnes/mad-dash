// Publish confirmation: optional release note (≤140 chars) + the read-only
// change list, then POST /dashboards/{ulid}/publish. The server dedups
// byte-identical snapshots — meta.deduped surfaces as the "nothing changed"
// toast variant instead of a fake new version.
import { Loader2, Rocket } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { errorText } from '@/lib/error-text';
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
  beforePublish: () => Promise<boolean>;
  /** No published version yet — v1 will be created. */
  firstVersion: boolean;
  changes: DashboardChange[];
  /** Whether `changes` is an answer yet — see ChangesState. */
  changesState?: ChangesState;
  names: Record<string, string>;
  /** The customers have copies of it, which do not change by themselves. */
  template?: boolean;
}

export function PublishModal({
  open,
  onOpenChange,
  dashboardUlid,
  beforePublish,
  firstVersion,
  changes,
  changesState = 'ready',
  names,
  template,
}: Props) {
  const { t } = useTranslation('dash');
  const navigate = useNavigate();
  const [notes, setNotes] = useState('');
  const [preparing, setPreparing] = useState(false);
  const [saveFailed, setSaveFailed] = useState(false);
  const mutation = usePublishDashboard(dashboardUlid);

  const pending = preparing || mutation.isPending;
  const close = (nextOpen: boolean) => {
    if (pending) return;
    setSaveFailed(false);
    if (!nextOpen) setNotes('');
    onOpenChange(nextOpen);
  };

  const publish = async () => {
    if (pending) return;
    setPreparing(true);
    setSaveFailed(false);
    try {
      if (!(await beforePublish())) {
        setSaveFailed(true);
        return;
      }
      const { version, deduped } = await mutation.mutateAsync(notes.trim() || undefined);
      if (deduped) toast.info(t('publishModal.deduped'));
      else
        toast.success(t('publishModal.success', { version: version.version }), {
          action: template
            ? {
                label: t('templates:copiesOf'),
                onClick: () => void navigate(`/customers/templates/${dashboardUlid}`),
              }
            : undefined,
        });
      setNotes('');
      onOpenChange(false);
    } catch (error) {
      toast.error(errorText(error, t('publishModal.error')));
    } finally {
      setPreparing(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('publishModal.title')}</DialogTitle>
          <DialogDescription>{t('publishModal.description')}</DialogDescription>
        </DialogHeader>

        <form
          className="contents"
          onSubmit={(event) => {
            event.preventDefault();
            void publish();
          }}
        >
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
              disabled={pending}
              value={notes}
              onChange={(e) => setNotes(e.target.value.slice(0, NOTES_MAX))}
            />
          </div>

          <div className="rounded-md border bg-secondary/30 px-3 py-2">
            <p className="text-xs font-medium text-muted-foreground">
              {firstVersion ? t('publishModal.firstVersion') : t('publishModal.changesTitle')}
            </p>
            {/* The first one is not without changes: there is nothing to compare it with. */}
            {!(firstVersion && changes.length === 0) && (
              <div className="mt-1 max-h-48 overflow-y-auto">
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
            )}
          </div>

          {saveFailed && (
            <p role="alert" className="text-sm text-destructive">
              {t('editor.publishSaveFailed')}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => close(false)} disabled={pending}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={pending}>
              {pending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Rocket className="h-4 w-4" />
              )}
              {t('publish')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
