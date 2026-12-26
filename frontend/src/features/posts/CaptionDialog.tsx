import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { useCaptions } from './api';
import { area } from './styles';

/** The assistant suggests, and the person takes one or none. */
export function CaptionDialog({
  text,
  networks,
  onChoose,
  onClose,
}: {
  text: string;
  networks: string[];
  onChoose: (text: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation('posts');
  const captions = useCaptions();
  const [ask, setAsk] = useState('');
  const id = useId();
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('caption.title')}</DialogTitle>
          <DialogDescription>{t('caption.hint')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            captions.mutate({ ask: ask.trim(), text, networks });
          }}
        >
          <Label htmlFor={id}>{t('caption.ask')}</Label>
          <textarea
            id={id}
            required
            rows={3}
            maxLength={2000}
            className={area}
            placeholder={t('caption.example')}
            value={ask}
            onChange={(event) => setAsk(event.target.value)}
          />
          <Button
            type="submit"
            className="self-end"
            disabled={captions.isPending || ask.trim() === ''}
          >
            {t(captions.isPending ? 'caption.writing' : 'caption.suggest')}
          </Button>
        </form>
        {captions.isError && (
          <p role="alert" className="text-sm text-destructive">
            {errorText(captions.error, t('caption.failed'))}
          </p>
        )}
        <ul aria-live="polite" className="flex flex-col gap-2">
          {captions.data?.map((one, index) => (
            <li key={index} className="flex flex-col gap-2 rounded-lg border p-3 text-sm">
              <p className="whitespace-pre-wrap break-words">{one}</p>
              <Button
                size="sm"
                variant="outline"
                className="self-end"
                aria-label={t('caption.useNumber', { number: index + 1 })}
                onClick={() => onChoose(one)}
              >
                {t(text.trim() === '' ? 'caption.use' : 'caption.replace')}
              </Button>
            </li>
          ))}
        </ul>
        {captions.data?.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('caption.failed')}</p>
        )}
      </DialogContent>
    </Dialog>
  );
}
