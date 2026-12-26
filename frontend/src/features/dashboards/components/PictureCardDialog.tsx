/** The picture in a dashboard: the file, what it says to who cannot see it, and where it leads. */
import { Upload } from 'lucide-react';
import { type FormEvent, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { brandApi } from '@/features/brand/api';
import { preparePicture } from '@/features/brand/prepare-picture';
import { problemOf } from '@/features/brand/problem';
import { PictureCard } from '@/shared/layout/PictureCard';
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
import { MAX_TEXT_LENGTH } from '../lib/layout';
import type { TextItem } from '../types';
import { SpotsEditor } from './SpotsEditor';
import { fieldsOf, isComplete, LinkTarget, targetOf } from './LinkTarget';

export type PictureFields = Pick<TextItem, 'picture' | 'text' | 'dashboard' | 'url' | 'spots'>;

interface Props {
  dashUlid: string;
  item?: TextItem;
  /** Every widget of the dashboard. */
  used: string[];
  load: (picture: string) => Promise<Blob>;
  onSave: (fields: PictureFields) => void;
  onClose: () => void;
}

export function PictureCardDialog({ dashUlid, item, used, load, onSave, onClose }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const picker = useRef<HTMLInputElement>(null);
  const [picture, setPicture] = useState(item?.picture ?? '');
  const [text, setText] = useState(item?.text ?? '');
  const [target, setTarget] = useState(() => targetOf(item, 'none'));
  const [spots, setSpots] = useState(item?.spots ?? []);
  const [isSending, setSending] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const canSave = picture !== '' && !isSending && isComplete(target);

  const send = async (file: File) => {
    setSending(true);
    setProblem(null);
    try {
      setPicture((await brandApi.sendPicture(await preparePicture(file))).ulid);
    } catch (error) {
      setProblem(problemOf(error, t));
    } finally {
      setSending(false);
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSave) return;
    onSave({ picture, text: text.trim(), ...fieldsOf(target), spots });
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{t(item ? 'picture.edit' : 'picture.new')}</DialogTitle>
            <DialogDescription>{t('picture.description')}</DialogDescription>
          </DialogHeader>
          {picture !== '' && target.kind !== 'none' && (
            <div className="h-40">
              <PictureCard picture={picture} text={text} load={load} />
            </div>
          )}
          <div className="flex flex-col gap-1.5">
            <input
              ref={picker}
              type="file"
              className="sr-only"
              tabIndex={-1}
              aria-hidden="true"
              data-testid="picture-file"
              accept="image/png,image/jpeg,image/svg+xml,image/webp"
              onChange={(event) => {
                const file = event.target.files?.[0];
                event.target.value = '';
                if (file) void send(file);
              }}
            />
            <Button
              type="button"
              variant="outline"
              className="self-start"
              disabled={isSending}
              onClick={() => picker.current?.click()}
            >
              <Upload aria-hidden className="h-4 w-4" />
              {t(
                isSending
                  ? 'picture.sending'
                  : picture === ''
                    ? 'picture.choose'
                    : 'picture.change',
              )}
            </Button>
            {problem !== null && (
              <p role="alert" className="text-xs text-destructive">
                {problem}
              </p>
            )}
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-text`}>{t('picture.text')}</Label>
            <Input
              id={`${id}-text`}
              value={text}
              maxLength={MAX_TEXT_LENGTH}
              aria-describedby={`${id}-hint`}
              onChange={(event) => setText(event.target.value)}
            />
            <p id={`${id}-hint`} className="text-xs text-muted-foreground">
              {t('picture.textHint')}
            </p>
          </div>
          {spots.length === 0 && (
            <LinkTarget dashUlid={dashUlid} target={target} isOptional onChange={setTarget} />
          )}
          {picture !== '' && target.kind === 'none' && (
            <SpotsEditor
              dashUlid={dashUlid}
              picture={picture}
              text={text}
              load={load}
              spots={spots}
              used={used}
              onChange={setSpots}
            />
          )}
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
