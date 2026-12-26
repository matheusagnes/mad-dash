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
import { errorText } from '@/lib/error-text';
import type { EventNumber } from '@/shared/blocks/types';
import { toast } from '@/shared/ui/sonner';
import { useCreateEvent, useTimelines } from '../queries';
import type { EventPayload } from '../types';

const EventFormDialog = lazy(() =>
  import('./EventFormDialog').then((m) => ({ default: m.EventFormDialog })),
);

/** What the number of the new event is of: a card, as it is being read. */
export interface MarkedCard {
  numbers: EventNumber[];
  /** The label of the point of a chart. */
  point?: string;
  asked: Pick<EventPayload, 'widget' | 'dashboard' | 'params' | 'filters'>;
}

export function MarkEventLauncher({
  at,
  card,
  onClose,
}: {
  /** Pre-filled date ('YYYY-MM-DD' or 'YYYY-MM-DDTHH:mm'); null = closed. */
  at: string | null;
  card?: MarkedCard;
  onClose: () => void;
}) {
  const { t } = useTranslation('timelines');
  // Only fetched while the dialog is open — a dashboard of twenty cells mounts
  // twenty of these, and none of them may cost a request until somebody
  // actually reaches for the flow.
  const timelines = useTimelines({}, at !== null);
  const create = useCreateEvent();

  const submit = (timeline: string, { metric, ...payload }: EventPayload) => {
    // One without a name is the only one that the card has.
    const number =
      card && metric !== undefined
        ? {
            ...card.asked,
            ...(metric === '' ? {} : { metric }),
            ...(card.point === undefined ? {} : { point: card.point }),
          }
        : {};
    create.mutate(
      { timeline, payload: { ...payload, ...number } },
      {
        onSuccess: () => {
          close();
          toast.success(t('toast.eventCreated'));
        },
      },
    );
  };

  const close = () => {
    create.reset();
    onClose();
  };

  // The form starts with the first timeline, so it waits for them.
  if (at === null || timelines.isPending) return null;

  return (
    <Suspense fallback={null}>
      <EventFormDialog
        open
        timelines={timelines.data?.items ?? []}
        initialAt={at}
        pending={create.isPending}
        numbers={card?.numbers}
        error={create.isError ? errorText(create.error) : undefined}
        onOpenChange={(open) => {
          if (!open) close();
        }}
        onSubmit={submit}
      />
    </Suspense>
  );
}
