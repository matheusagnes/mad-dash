/** The page of another site inside of a dashboard. */
import { type FormEvent, useId, useState } from 'react';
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
import { MAX_TEXT_TITLE } from '../lib/layout';
import type { TextItem } from '../types';
import { isLink } from './LinkTarget';

interface Props {
  item?: TextItem;
  onSave: (fields: Pick<TextItem, 'title' | 'url'>) => void;
  onClose: () => void;
}

export function PageCardDialog({ item, onSave, onClose }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [title, setTitle] = useState(item?.title ?? '');
  const [url, setUrl] = useState(item?.url ?? '');
  const isWrong = url.trim() !== '' && !isLink(url.trim());
  const canSave = title.trim() !== '' && isLink(url.trim());

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSave) return;
    onSave({ title: title.trim(), url: url.trim() });
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{t(item ? 'page.edit' : 'page.new')}</DialogTitle>
            <DialogDescription>{t('page.description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>{t('link.title')}</Label>
            <Input
              id={`${id}-title`}
              value={title}
              maxLength={MAX_TEXT_TITLE}
              onChange={(event) => setTitle(event.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-url`}>{t('link.url')}</Label>
            <Input
              id={`${id}-url`}
              type="url"
              inputMode="url"
              placeholder="https://"
              value={url}
              aria-invalid={isWrong}
              aria-describedby={`${id}-hint`}
              onChange={(event) => setUrl(event.target.value)}
            />
            <p
              id={`${id}-hint`}
              className={isWrong ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'}
            >
              {t(isWrong ? 'link.wrongUrl' : 'page.hint')}
            </p>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={!canSave}>
              {t('common:save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
