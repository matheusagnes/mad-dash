/** The header and footer that a report shares with others, and the form that writes one. */
import { Pencil, Plus } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import {
  useDeleteLetterhead,
  useLetterheads,
  useSaveLetterhead,
  type Letterhead,
} from '../../letterheads';
import type { ReportBand } from '../../types';
import { ChoiceField, TextField } from '../prefs/fields';
import { BandTexts } from './BandTexts';

const MOST_BYTES = 200 * 1024;
const PICTURES = ['image/png', 'image/jpeg', 'image/svg+xml'];

export function LetterheadField({
  value,
  onChange,
}: {
  value: string | undefined;
  onChange: (ulid: string | undefined) => void;
}) {
  const { t } = useTranslation('builder');
  const query = useLetterheads();
  /** `null` is a new one. */
  const [editing, setEditing] = useState<Letterhead | null>();
  const all = query.data ?? [];
  const chosen = all.find(({ ulid }) => ulid === value);

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <ChoiceField
        label={t('report.letterhead')}
        hint={t('report.letterheadHint')}
        value={value ?? ''}
        options={[
          { value: '', label: t('report.noLetterhead') },
          ...all.map(({ ulid, name }) => ({ value: ulid, label: name })),
          ...(value !== undefined && chosen === undefined
            ? [{ value, label: t(query.isSuccess ? 'report.goneLetterhead' : 'common:loading') }]
            : []),
        ]}
        onChange={(ulid) => onChange(ulid || undefined)}
      />
      {query.isError && (
        <p role="alert" className="text-xs text-destructive">
          {t('report.letterheadsFailed')}{' '}
          <button type="button" className="underline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </button>
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" size="sm" onClick={() => setEditing(null)}>
          <Plus aria-hidden className="h-4 w-4" />
          {t('report.newLetterhead')}
        </Button>
        {chosen !== undefined && (
          <Button variant="outline" size="sm" onClick={() => setEditing(chosen)}>
            <Pencil aria-hidden className="h-4 w-4" />
            {t('report.editLetterhead')}
          </Button>
        )}
      </div>
      <Dialog
        open={editing !== undefined}
        onOpenChange={(open) => {
          if (!open) setEditing(undefined);
        }}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {t(editing ? 'report.editLetterhead' : 'report.newLetterhead')}
            </DialogTitle>
            <DialogDescription>{t('report.letterheadShared')}</DialogDescription>
          </DialogHeader>
          {editing !== undefined && (
            <LetterheadForm
              letterhead={editing}
              onSaved={(saved) => {
                onChange(saved?.ulid);
                setEditing(undefined);
              }}
              onCancel={() => setEditing(undefined)}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function LetterheadForm({
  letterhead,
  onSaved,
  onCancel,
}: {
  letterhead: Letterhead | null;
  /** Without one it was deleted. */
  onSaved: (saved?: Letterhead) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation('builder');
  const { t: tErrors } = useTranslation('errors');
  const id = useId();
  const save = useSaveLetterhead();
  const remove = useDeleteLetterhead();
  const [name, setName] = useState(letterhead?.name);
  const [logo, setLogo] = useState(letterhead?.logo ?? null);
  const [isBadLogo, setIsBadLogo] = useState(false);
  const [header, setHeader] = useState<ReportBand>(letterhead?.header ?? {});
  const [footer, setFooter] = useState<ReportBand>(letterhead?.footer ?? {});

  const failed = save.error ?? remove.error;
  const details = failed instanceof ApiError ? failed.details : undefined;
  const problem = !failed
    ? undefined
    : details?.name !== undefined
      ? t('report.letterheadTaken')
      : details?.logo !== undefined
        ? t('report.badLogo')
        : failed instanceof ApiError
          ? errorText(failed)
          : tErrors('http.unexpected');

  const choose = (file: File | undefined) => {
    if (!file) return;
    if (!PICTURES.includes(file.type) || file.size > MOST_BYTES) {
      setIsBadLogo(true);
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      setIsBadLogo(false);
      setLogo(reader.result as string);
    };
    reader.onerror = () => setIsBadLogo(true);
    reader.readAsDataURL(file);
  };

  return (
    <form
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
        save.mutate(
          {
            ulid: letterhead?.ulid,
            name: (name ?? '').trim(),
            logo,
            // Without a text the pages have their usual ones.
            header: Object.values(header).some(Boolean) ? header : null,
            footer: Object.values(footer).some(Boolean) ? footer : null,
          },
          { onSuccess: (saved) => onSaved(saved) },
        );
      }}
    >
      <TextField
        label={t('report.letterheadName')}
        maxLength={80}
        value={name}
        onChange={setName}
      />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-logo`}>{t('report.logo')}</Label>
        {logo !== null && (
          <div className="flex flex-wrap items-center gap-3">
            {/* Paper is white, whatever the theme is. */}
            <img
              src={logo}
              alt={t('report.logo')}
              className="max-h-16 max-w-48 rounded border border-border bg-white object-contain p-2"
            />
            <Button type="button" variant="ghost" size="sm" onClick={() => setLogo(null)}>
              {t('report.noLogo')}
            </Button>
          </div>
        )}
        <input
          id={`${id}-logo`}
          type="file"
          accept={PICTURES.join(',')}
          aria-describedby={`${id}-logo-hint`}
          className="w-full min-w-0 text-sm file:mr-3 file:rounded-md file:border file:border-input file:bg-background file:px-3 file:py-1.5 file:text-sm file:text-foreground"
          onChange={(event) => choose(event.target.files?.[0])}
        />
        <p
          id={`${id}-logo-hint`}
          role={isBadLogo ? 'alert' : undefined}
          className={isBadLogo ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'}
        >
          {t(isBadLogo ? 'report.badLogo' : 'report.logoHint')}
        </p>
      </div>
      <fieldset className="flex min-w-0 flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{t('report.top')}</legend>
        <BandTexts band={header} onChange={setHeader} />
      </fieldset>
      <fieldset className="flex min-w-0 flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{t('report.bottom')}</legend>
        <BandTexts band={footer} onChange={setFooter} />
      </fieldset>
      <p className="text-xs text-muted-foreground">{t('report.words')}</p>
      {problem !== undefined && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      <DialogFooter className="gap-2">
        {letterhead !== null && (
          <Button
            type="button"
            variant="ghost"
            className="text-destructive sm:mr-auto"
            disabled={remove.isPending}
            onClick={() =>
              remove.mutate(letterhead.ulid, {
                onSuccess: () => {
                  toast.success(t('report.letterheadDeleted', { name: letterhead.name }));
                  onSaved();
                },
              })
            }
          >
            {t('common:delete')}
          </Button>
        )}
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button type="submit" disabled={!name?.trim() || save.isPending}>
          {t('common:save')}
        </Button>
      </DialogFooter>
    </form>
  );
}
