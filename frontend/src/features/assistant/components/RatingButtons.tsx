import { ThumbsDown, ThumbsUp } from 'lucide-react';
import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { toast } from '@/shared/ui/sonner';
import type { Rating } from '../api';
import { useChatStore, type ChatMessage } from '../chat-store';

/** Says whether an answer was good. One that was not may say why. */
export function RatingButtons({ message }: { message: ChatMessage }) {
  const { t } = useTranslation('assistant');
  const id = useId();
  const rate = useChatStore((state) => state.rate);
  const [asking, setAsking] = useState(false);
  const [remark, setRemark] = useState('');

  const send = async (rating: Rating | null, why?: string) => {
    if (!(await rate(message.id, rating, why))) toast.error(t('rating.failed'));
  };
  const press = (rating: Rating) => {
    const chosen = message.rating === rating ? null : rating;
    setAsking(chosen === 'down');
    void send(chosen);
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setAsking(false);
    if (remark.trim() !== '') void send('down', remark.trim());
    setRemark('');
  };

  return (
    <>
      {(['up', 'down'] as const).map((rating) => {
        const Icon = rating === 'up' ? ThumbsUp : ThumbsDown;
        const isChosen = message.rating === rating;
        return (
          <button
            key={rating}
            type="button"
            aria-label={t(`rating.${rating}`)}
            aria-pressed={isChosen}
            className={cn(
              'grid h-6 w-6 place-items-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground max-lg:h-11 max-lg:w-11',
              isChosen && 'bg-muted text-foreground',
            )}
            onClick={() => press(rating)}
          >
            <Icon aria-hidden className="h-3 w-3" />
          </button>
        );
      })}
      {asking && (
        <form className="flex w-full items-end gap-1.5" onSubmit={submit}>
          <div className="min-w-0 flex-1">
            <label htmlFor={id} className="text-[11px] text-muted-foreground">
              {t('rating.why')}
            </label>
            <Input
              id={id}
              className="h-8 text-xs"
              value={remark}
              maxLength={1000}
              onChange={(event) => setRemark(event.target.value)}
            />
          </div>
          <Button type="submit" size="sm" variant="outline">
            {t('rating.send')}
          </Button>
        </form>
      )}
    </>
  );
}
