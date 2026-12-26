/** The card that takes the reader to another dashboard or to an address outside. */
import { useId, useState, type FormEvent } from 'react';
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
import { MAX_TEXT_LENGTH, MAX_TEXT_TITLE } from '../lib/layout';
import type { TextItem } from '../types';
import { fieldsOf, isComplete, LinkTarget, targetOf } from './LinkTarget';

export type LinkFields = Pick<TextItem, 'title' | 'text' | 'dashboard' | 'url'>;

interface Props {
  /** The dashboard being edited, which a card of its own would only reload. */
  dashUlid: string;
  item?: TextItem;
  onSave: (fields: LinkFields) => void;
  onClose: () => void;
}

export function LinkCardDialog({ dashUlid, item, onSave, onClose }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [title, setTitle] = useState(item?.title ?? '');
  const [text, setText] = useState(item?.text ?? '');
  const [target, setTarget] = useState(() => targetOf(item, 'dashboard'));
  const canSave = title.trim() !== '' && isComplete(target);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSave) return;
    onSave({
      title: title.trim(),
      text: text.trim(),
      ...fieldsOf(target),
    });
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{t(item ? 'link.edit' : 'link.new')}</DialogTitle>
            <DialogDescription>{t('link.description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>{t('link.title')}</Label>
            <Input
              id={`${id}-title`}
              value={title}
              maxLength={MAX_TEXT_TITLE}
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-text`}>{t('link.text')}</Label>
            <Input
              id={`${id}-text`}
              value={text}
              maxLength={MAX_TEXT_LENGTH}
              onChange={(e) => setText(e.target.value)}
            />
          </div>
          <LinkTarget dashUlid={dashUlid} target={target} onChange={setTarget} />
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
