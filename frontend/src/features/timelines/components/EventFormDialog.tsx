/**
 * Add / edit one event. This is the ten-second flow, so it is built for the
 * keyboard: the date arrives pre-filled (from the chart point you clicked, or
 * today), focus lands on the title, and Enter saves.
 *
 * `timelines` is the picker the dialog needs when it is opened from a CHART —
 * there is no ambient timeline there. When it is opened from a timeline's own
 * row the picker starts on that one.
 *
 * The form is its OWN component, mounted only while the dialog is open, so
 * "seed the fields from the event / the clicked date" is a fresh mount rather
 * than a state reset inside an effect.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { EventNumberText } from '@/shared/blocks/EventNumberText';
import { formatNumber } from '@/shared/blocks/format';
import type { EventNumber } from '@/shared/blocks/types';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { today } from '../lib/mark-event';
import type { EventPayload, Timeline, TimelineEvent } from '../types';

interface Props {
  open: boolean;
  event?: TimelineEvent;
  timelines: Timeline[];
  /** Pre-selected timeline (a row's own "add event"). */
  timelineUlid?: string;
  /** Pre-filled date — 'YYYY-MM-DD' or 'YYYY-MM-DDTHH:mm'. */
  initialAt?: string;
  pending: boolean;
  onOpenChange: (open: boolean) => void;
  /** The numbers of the card that it is opened from, which one may go with the event. */
  numbers?: EventNumber[];
  /** What the server says about the last try. */
  error?: string;
  onSubmit: (timeline: string, payload: EventPayload) => void;
  /** Offered when the organization has no timeline yet — the empty case. */
  onCreateTimeline?: () => void;
}

export function EventFormDialog({ open, onOpenChange, ...rest }: Props) {
  const { t } = useTranslation('timelines');

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{rest.event ? t('event.editTitle') : t('event.createTitle')}</DialogTitle>
          <DialogDescription>{t('event.description')}</DialogDescription>
        </DialogHeader>
        {open && <Form {...rest} onCancel={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function Form({
  event,
  timelines,
  timelineUlid,
  initialAt,
  pending,
  numbers = [],
  error,
  onSubmit,
  onCancel,
  onCreateTimeline,
}: Omit<Props, 'open' | 'onOpenChange'> & { onCancel: () => void }) {
  const { t } = useTranslation('timelines');
  const seeded = event?.at ?? initialAt ?? today();

  const [title, setTitle] = useState(event?.title ?? '');
  const [description, setDescription] = useState(event?.description ?? '');
  const [at, setAt] = useState(seeded);
  const [withTime, setWithTime] = useState(seeded.includes('T'));
  const [timeline, setTimeline] = useState(
    event?.timeline?.ulid ?? timelineUlid ?? timelines[0]?.ulid ?? '',
  );

  /** Its place in the list, or empty for none. */
  const [number, setNumber] = useState(numbers.length > 0 ? '0' : '');
  const [keeps, setKeeps] = useState(true);

  /** Switching the time toggle keeps the DAY and only changes the precision. */
  const toggleTime = (next: boolean) => {
    setWithTime(next);
    setAt((current) => {
      const day = current.slice(0, 10);
      return next ? `${day}T09:00` : day;
    });
  };

  const submit = () => {
    if (title.trim() === '' || timeline === '') return;
    onSubmit(timeline, {
      title: title.trim(),
      at,
      description: description.trim() === '' ? null : description.trim(),
      ...(number === '' ? {} : { metric: numbers[Number(number)].label }),
      ...(event?.number && !keeps ? { widget: null } : {}),
    });
  };

  if (timelines.length === 0 && event === undefined) {
    return (
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-foreground">{t('event.noTimeline')}</p>
        <Button onClick={onCreateTimeline}>{t('event.createTimeline')}</Button>
      </div>
    );
  }

  return (
    <>
      <div className="flex min-w-0 flex-col gap-4">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="ev-title">{t('event.title')}</Label>
          <Input
            id="ev-title"
            value={title}
            autoFocus
            placeholder={t('event.titlePlaceholder')}
            onChange={(e) => setTitle(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && submit()}
          />
        </div>

        <div className="flex items-end gap-3">
          <div className="flex flex-1 flex-col gap-1.5">
            <Label htmlFor="ev-at">{t('event.date')}</Label>
            <Input
              id="ev-at"
              type={withTime ? 'datetime-local' : 'date'}
              value={at}
              onChange={(e) => setAt(e.target.value)}
            />
          </div>
          <label className="flex items-center gap-2 pb-2 text-xs text-muted-foreground">
            <Switch checked={withTime} onCheckedChange={toggleTime} />
            {t('event.withTime')}
          </label>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="ev-desc">{t('event.descriptionField')}</Label>
          <Input
            id="ev-desc"
            value={description}
            placeholder={t('event.descriptionPlaceholder')}
            onChange={(e) => setDescription(e.target.value)}
          />
        </div>

        {numbers.length > 0 && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ev-number">{t('event.number')}</Label>
            <NativeSelect
              id="ev-number"
              aria-describedby="ev-number-hint"
              value={number}
              onChange={(e) => setNumber(e.target.value)}
            >
              {numbers.map((one, i) => (
                <option key={i} value={i}>
                  {one.label === '' ? '' : `${one.label}: `}
                  {formatNumber(one.value, one.format ?? undefined)}
                </option>
              ))}
              <option value="">{t('event.noNumber')}</option>
            </NativeSelect>
            <p id="ev-number-hint" className="text-xs text-muted-foreground">
              {t('event.numberHint')}
            </p>
          </div>
        )}

        {event?.number && (
          <label className="flex items-center justify-between gap-3 text-sm">
            <span className="min-w-0 truncate">
              <EventNumberText number={event.number} />
            </span>
            <span className="flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
              {t('event.keepNumber')}
              <Switch checked={keeps} onCheckedChange={setKeeps} />
            </span>
          </label>
        )}

        {timelines.length > 0 && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ev-timeline">{t('event.timeline')}</Label>
            <Select value={timeline} onValueChange={setTimeline}>
              <SelectTrigger id="ev-timeline">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {timelines.map((tl) => (
                  <SelectItem key={tl.ulid} value={tl.ulid}>
                    {tl.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}
        {error !== undefined && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button disabled={pending || title.trim() === '' || timeline === ''} onClick={submit}>
          {event ? t('event.save') : t('event.create')}
        </Button>
      </DialogFooter>
    </>
  );
}
