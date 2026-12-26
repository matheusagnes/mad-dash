/** Settings › Appearance › Brand: the name, the pictures, the color and the font. */
import { Trash2, Upload } from 'lucide-react';
import { type FormEvent, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { apiUrl } from '@/lib/http';
import { brandFile } from '@/shared/look';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { brandApi, type BrandPatch, type BrandSettings } from './api';
import { ColorField } from './ColorField';
import { preparePicture } from './prepare-picture';
import { problemOf } from './problem';
import { useBrand, useThemes, useUpdateBrand } from './queries';
import { APP_NAME } from './studio-look';

const FILES = ['logo', 'logoDark', 'icon', 'font'] as const;
type FileKind = (typeof FILES)[number];

const USUAL = ' ';

export function BrandPanel() {
  const { t } = useTranslation('brand');
  const brand = useBrand();

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h3 className="text-base font-semibold text-foreground">{t('title')}</h3>
        <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>
      {brand.isPending ? (
        <Skeleton className="h-64 w-full" />
      ) : brand.isError ? (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {t('failed')}
          <Button variant="outline" size="sm" onClick={() => void brand.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      ) : (
        <BrandForm settings={brand.data} />
      )}
    </section>
  );
}

function BrandForm({ settings }: { settings: BrandSettings }) {
  const { t } = useTranslation('brand');
  const id = useId();
  const update = useUpdateBrand();
  const themes = useThemes();
  const [name, setName] = useState(settings.name);
  const [accent, setAccent] = useState(settings.accent);
  const [busy, setBusy] = useState<FileKind | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const isChanged = name.trim() !== settings.name || accent !== settings.accent;
  const isBusy = update.isPending || busy !== null;

  const save = async (patch: BrandPatch) => {
    setProblem(null);
    try {
      await update.mutateAsync(patch);
      toast.success(t('saved'));
    } catch (error) {
      setProblem(problemOf(error, t));
    }
  };

  const send = async (kind: FileKind, file: File) => {
    setBusy(kind);
    setProblem(null);
    try {
      const sent = await brandApi.sendFile(
        kind === 'font' ? file : await preparePicture(file),
        kind === 'font' ? 'font' : 'picture',
      );
      await save({ [kind]: sent.ulid });
    } catch (error) {
      setProblem(problemOf(error, t));
    } finally {
      setBusy(null);
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    void save({ name: name.trim(), accent });
  };

  return (
    <div className="flex flex-col gap-4">
      <form className="flex flex-col gap-3 rounded-lg border border-border p-4" onSubmit={submit}>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-name`}>{t('name')}</Label>
          <Input
            id={`${id}-name`}
            className="sm:max-w-sm"
            value={name}
            maxLength={60}
            placeholder={APP_NAME}
            onChange={(event) => setName(event.target.value)}
          />
          <p className="text-xs text-muted-foreground">{t('nameHint')}</p>
        </div>
        <ColorField
          label={t('accent')}
          value={accent}
          starter="#1e55e8"
          disabled={isBusy}
          onChange={setAccent}
        />
        <Button type="submit" size="sm" className="self-start" disabled={isBusy || !isChanged}>
          {t('common:save')}
        </Button>
      </form>

      {problem !== null && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}

      <ul className="divide-y divide-border rounded-lg border border-border">
        {FILES.map((kind) => (
          <FileRow
            key={kind}
            kind={kind}
            settings={settings}
            isSending={busy === kind}
            isBusy={isBusy}
            onSend={(file) => void send(kind, file)}
            onRemove={() => void save({ [kind]: null })}
          />
        ))}
      </ul>

      <div className="flex flex-col gap-1.5 rounded-lg border border-border p-4">
        <Label>{t('usualTheme')}</Label>
        <Select
          value={settings.theme === '' ? USUAL : settings.theme}
          disabled={isBusy || themes.isPending}
          onValueChange={(next) => void save({ theme: next === USUAL ? null : next })}
        >
          <SelectTrigger className="w-full sm:w-72" aria-label={t('usualTheme')}>
            <SelectValue placeholder={t('themes.none')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={USUAL}>{t('themes.none')}</SelectItem>
            {(themes.data ?? []).map((theme) => (
              <SelectItem key={theme.ulid} value={theme.ulid}>
                {theme.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-xs text-muted-foreground">{t('usualThemeHint')}</p>
      </div>

      <p className="text-xs text-muted-foreground">
        {t(settings.doorstep ? 'doorstep.here' : 'doorstep.other')}
        {settings.logo !== '' && !settings.mailLogo && ` ${t('mailLogo')}`}
      </p>
    </div>
  );
}

interface RowProps {
  kind: FileKind;
  settings: BrandSettings;
  isSending: boolean;
  isBusy: boolean;
  onSend: (file: File) => void;
  onRemove: () => void;
}

function FileRow({ kind, settings, isSending, isBusy, onSend, onRemove }: RowProps) {
  const { t } = useTranslation('brand');
  const picker = useRef<HTMLInputElement>(null);
  const name = t(`files.${kind}`);
  const isFont = kind === 'font';
  const address = isFont ? undefined : brandFile(settings.shown?.[kind], apiUrl(''));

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
      {isFont && settings.shown?.font && (
        <span className="text-sm">{settings.shown.font.family}</span>
      )}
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
          aria-label={t(settings[kind] === '' ? 'files.choose' : 'files.change', { name })}
          onClick={() => picker.current?.click()}
        >
          <Upload aria-hidden className="h-4 w-4" />
          {t(isSending ? 'files.sending' : settings[kind] === '' ? 'files.send' : 'files.swap')}
        </Button>
        {settings[kind] !== '' && (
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
