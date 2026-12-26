import { Trash2, Upload } from 'lucide-react';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { apiUrl } from '@/lib/http';
import { type Brand, brandFile } from '@/shared/look';
import { Button } from '@/shared/ui/button';

export type FileKind = 'logo' | 'logoDark' | 'icon' | 'font';

interface RowProps {
  kind: FileKind;
  isSet: boolean;
  shown: Brand | null;
  isSending: boolean;
  isBusy: boolean;
  onSend: (file: File) => void;
  onRemove: () => void;
}

/** One file of a brand: what it is for, how it looks, and changing it. */
export function FileRow({ kind, isSet, shown, isSending, isBusy, onSend, onRemove }: RowProps) {
  const { t } = useTranslation('brand');
  const picker = useRef<HTMLInputElement>(null);
  const name = t(`files.${kind}`);
  const isFont = kind === 'font';
  const address = isFont ? undefined : brandFile(shown?.[kind], apiUrl(''));

  return (
    <li className="flex flex-wrap items-center gap-3 p-4">
      <div className="min-w-0 flex-1 basis-48">
        <p className="text-sm font-medium">{name}</p>
        <p className="text-xs text-muted-foreground">{t(`files.${kind}Hint`)}</p>
      </div>
      {address !== undefined && (
        // Each one over what it is made for.
        <span
          className="flex h-12 items-center rounded border border-border px-2"
          style={{ background: kind === 'logoDark' ? '#151b28' : '#ffffff' }}
        >
          <img src={address} alt={name} className="h-9 w-auto max-w-40 object-contain" />
        </span>
      )}
      {isFont && shown?.font && <span className="text-sm">{shown.font.family}</span>}
      <input
        ref={picker}
        type="file"
        className="sr-only"
        tabIndex={-1}
        aria-hidden="true"
        data-testid={`brand-${kind}`}
        accept={isFont ? '.ttf,.otf' : 'image/png,image/jpeg,image/svg+xml'}
        onChange={(event) => {
          const file = event.target.files?.[0];
          event.target.value = '';
          if (file) onSend(file);
        }}
      />
      <div className="flex gap-1">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={isBusy}
          aria-label={t(isSet ? 'files.change' : 'files.choose', { name })}
          onClick={() => picker.current?.click()}
        >
          <Upload aria-hidden className="h-4 w-4" />
          {t(isSending ? 'files.sending' : isSet ? 'files.swap' : 'files.send')}
        </Button>
        {isSet && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-9 w-9"
            disabled={isBusy}
            aria-label={t('files.remove', { name })}
            onClick={onRemove}
          >
            <Trash2 aria-hidden className="h-4 w-4" />
          </Button>
        )}
      </div>
    </li>
  );
}
