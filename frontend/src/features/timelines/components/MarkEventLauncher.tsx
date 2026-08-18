/**
 * The ten-second path: a date already chosen, a title to type, done.
 *
 * Mounted by a dashboard cell and driven by ONE prop — `at`, the pre-filled
 * date. Non-null means "open"; the cell sets it from the chart point the user
 * clicked ("marcar evento aqui") or from the toolbar button. Keeping the
 * trigger in the cell and the form here is what lets the whole dialog (and the
 * timeline list it needs) stay out of the studio's main chunk.
 */
import { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from '@/shared/ui/sonner';
import { useCreateEvent, useTimelines } from '../queries';
import type { EventPayload } from '../types';

const EventFormDialog = lazy(() =>
  import('./EventFormDialog').then((m) => ({ default: m.EventFormDialog })),
);

export function MarkEventLauncher({
  at,
  onClose,
}: {
  /** Pre-filled date ('YYYY-MM-DD' or 'YYYY-MM-DDTHH:mm'); null = closed. */
  at: string | null;
  onClose: () => void;
}) {
  const { t } = useTranslation('timelines');
  // Only fetched while the dialog is open — a dashboard of twenty cells mounts
  // twenty of these, and none of them may cost a request until somebody
  // actually reaches for the flow.
  const timelines = useTimelines({}, at !== null);
  const create = useCreateEvent();

  const submit = (timeline: string, payload: EventPayload) => {
    create.mutate(
      { timeline, payload },
      {
        onSuccess: () => {
          onClose();
          toast.success(t('toast.eventCreated'));
        },
      },
    );
  };

  if (at === null) return null;

  return (
    <Suspense fallback={null}>
      <EventFormDialog
        open
        timelines={timelines.data?.items ?? []}
        initialAt={at}
        pending={create.isPending}
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
        onSubmit={submit}
      />
    </Suspense>
  );
}
