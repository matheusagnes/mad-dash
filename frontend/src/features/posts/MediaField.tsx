import { ArrowLeft, ArrowRight, FolderOpen, Upload, X } from 'lucide-react';
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { type MediaFile, type MediaRef, useUpload } from './api';
import { LibraryDialog } from './LibraryDialog';
import { Media } from './Media';

const TYPES = 'image/jpeg,image/png,image/webp,image/gif,video/mp4,video/quicktime';

/** The pictures and videos of a post, in their order, with the words for who does not see them. */
export function MediaField({
  customer,
  files,
  chosen,
  onFound,
  onChange,
}: {
  customer: string;
  files: MediaFile[];
  chosen: MediaRef[];
  onFound: (file: MediaFile) => void;
  onChange: (change: (before: MediaRef[]) => MediaRef[]) => void;
}) {
  const { t } = useTranslation('posts');
  const upload = useUpload(customer);
  const input = useRef<HTMLInputElement>(null);
  const [isChoosing, setIsChoosing] = useState(false);
  const [failure, setFailure] = useState<unknown>(null);
  const [left, setLeft] = useState(0);
  const id = useId();

  const take = (file: MediaFile) => {
    onFound(file);
    onChange((before) =>
      before.some((one) => one.file === file.ulid)
        ? before
        : [...before, { file: file.ulid, alt: '' }],
    );
  };
  const send = async (list: FileList | null) => {
    const sent = [...(list ?? [])];
    setFailure(null);
    setLeft(sent.length);
    for (const file of sent) {
      try {
        take(await upload.mutateAsync(file));
      } catch (error) {
        setFailure(error);
      }
      setLeft((before) => before - 1);
    }
  };
  const move = (index: number, by: number) =>
    onChange((before) => {
      const next = [...before];
      const [one] = next.splice(index, 1);
      next.splice(index + by, 0, one);
      return next;
    });

  return (
    <div role="group" aria-labelledby={`${id}-label`} className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <p id={`${id}-label`} className="mr-auto text-sm font-medium">
          {t('media.title')}
        </p>
        <input
          ref={input}
          type="file"
          multiple
          accept={TYPES}
          className="hidden"
          aria-label={t('media.upload')}
          onChange={(event) => {
            void send(event.target.files);
            event.target.value = '';
          }}
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={left > 0}
          onClick={() => input.current?.click()}
        >
          <Upload aria-hidden className="h-4 w-4" />
          {left > 0 ? t('media.sending', { count: left }) : t('media.upload')}
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={() => setIsChoosing(true)}>
          <FolderOpen aria-hidden className="h-4 w-4" />
          {t('media.choose')}
        </Button>
      </div>
      {failure !== null && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(failure, t('media.failed'))}
        </p>
      )}
      {chosen.length > 0 && (
        <ul className="flex flex-col gap-2">
          {chosen.map((one, index) => {
            const file = files.find((found) => found.ulid === one.file);
            const name = file?.name ?? t('media.gone');
            return (
              <li key={one.file} className="flex items-center gap-3 rounded-lg border p-2">
                {file ? (
                  <Media file={file} alt={one.alt} className="h-14 w-14 shrink-0 rounded" />
                ) : (
                  <span className="h-14 w-14 shrink-0 rounded bg-muted" />
                )}
                <div className="min-w-0 flex-1">
                  <p className="truncate text-xs text-muted-foreground">{name}</p>
                  <Input
                    aria-label={t('media.altOf', { name })}
                    placeholder={t('media.alt')}
                    maxLength={2000}
                    className="mt-1 h-8 text-sm"
                    value={one.alt}
                    onChange={(event) =>
                      onChange((before) =>
                        before.map((each) =>
                          each.file === one.file ? { ...each, alt: event.target.value } : each,
                        ),
                      )
                    }
                  />
                </div>
                <div className="flex shrink-0 flex-wrap justify-end">
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    disabled={index === 0}
                    aria-label={t('media.earlier', { name })}
                    onClick={() => move(index, -1)}
                  >
                    <ArrowLeft aria-hidden className="h-4 w-4" />
                  </Button>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    disabled={index === chosen.length - 1}
                    aria-label={t('media.later', { name })}
                    onClick={() => move(index, 1)}
                  >
                    <ArrowRight aria-hidden className="h-4 w-4" />
                  </Button>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={t('media.remove', { name })}
                    onClick={() =>
                      onChange((before) => before.filter((each) => each.file !== one.file))
                    }
                  >
                    <X aria-hidden className="h-4 w-4" />
                  </Button>
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {isChoosing && (
        <LibraryDialog
          customer={customer}
          chosen={chosen.map((one) => one.file)}
          onChoose={take}
          onClose={() => setIsChoosing(false)}
        />
      )}
    </div>
  );
}
