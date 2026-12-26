/** The forms that write a template: a file of Word, or a sheet of labels. */
import { Download, Loader2 } from 'lucide-react';
import { type ReactNode, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChoiceField, NumberField, SwitchField } from '@/features/widgets/components/prefs/fields';
import { downloadBlob } from '@/lib/download';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { type DocumentTemplate, exportsApi, type Labels, type NewTemplate } from '../api';
import { fits, newLabels, place, SHEETS, sheetOf, withPlaces } from '../lib/labels';
import { useSaveTemplate, useTemplateFields } from '../queries';
import { useMessage } from '../useMessage';

interface FormProps {
  widget: string;
  /** Nothing for a new one. */
  template: DocumentTemplate | null;
  onDone: () => void;
}

/** What the server said of a template, in words that tell what to change in it. */
function useRefusal() {
  const { t } = useTranslation('exports');
  const message = useMessage();
  return (error: unknown) => {
    const details = error instanceof ApiError ? error.details : undefined;
    if (typeof details?.reason === 'string') {
      const said = t(`templates.reasons.${details.reason}`, {
        ...details,
        places: Array.isArray(details.places) ? details.places.map(String).join(', ') : '',
        defaultValue: '',
      });
      if (said) return withPlaces(said);
    }
    for (const field of ['name', 'file']) {
      const rules = details?.[field];
      const said =
        Array.isArray(rules) && t(`templates.reasons.${field}_${rules[0]}`, { defaultValue: '' });
      if (said) return said;
    }
    return message(error);
  };
}

function Form({
  widget,
  template,
  onDone,
  read,
  children,
}: FormProps & {
  read: () => Omit<NewTemplate, 'name' | 'ulid'> | null;
  children: ReactNode;
}) {
  const { t } = useTranslation('exports');
  const [name, setName] = useState(template?.name ?? '');
  const save = useSaveTemplate(widget);
  const refusal = useRefusal();
  const id = useId();
  const content = read();
  return (
    <form
      className="space-y-4 rounded-md border bg-muted/40 p-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (content) {
          save.mutate(
            { ulid: template?.ulid, name: name.trim(), ...content },
            { onSuccess: onDone },
          );
        }
      }}
    >
      <div className="space-y-1.5">
        <Label htmlFor={id}>{t('templates.name')}</Label>
        <Input
          id={id}
          autoFocus
          maxLength={120}
          value={name}
          placeholder={t('templates.nameExample')}
          onChange={(event) => setName(event.target.value)}
        />
      </div>
      {children}
      {save.isError && (
        <p role="alert" className="break-words text-sm text-destructive">
          {refusal(save.error)}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          type="submit"
          size="sm"
          className="max-sm:min-h-11"
          disabled={!name.trim() || !content || save.isPending}
        >
          {save.isPending && (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin motion-reduce:animate-none" />
          )}
          {t('templates.save')}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="max-sm:min-h-11"
          onClick={onDone}
        >
          {t('common:cancel')}
        </Button>
      </div>
    </form>
  );
}

/** The fields of the table as buttons. `onPick` puts one where the person is writing. */
function Fields({ widget, onPick }: { widget: string; onPick: (text: string) => void }) {
  const { t } = useTranslation('exports');
  const fields = useTemplateFields(widget);
  if (fields.isPending) return <Skeleton className="h-8 w-full" />;
  if (fields.isError || fields.data.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('templates.noFields')}</p>;
  }
  return (
    <div role="group" aria-label={t('templates.fields')} className="flex flex-wrap gap-1.5">
      {fields.data.map((field) => (
        <Button
          key={field}
          type="button"
          variant="outline"
          size="sm"
          className="h-7 max-w-full px-2 text-xs max-sm:min-h-11"
          onClick={() => onPick(place(field))}
        >
          <span className="truncate">{field}</span>
        </Button>
      ))}
    </div>
  );
}

export function WordForm(props: FormProps) {
  const { t, i18n } = useTranslation('exports');
  const [file, setFile] = useState<File>();
  const [saving, setSaving] = useState(false);
  const message = useMessage();
  const id = useId();

  const starter = async () => {
    setSaving(true);
    try {
      downloadBlob(
        await exportsApi.starter(props.widget, i18n.language),
        `${t('templates.starterName')}.docx`,
      );
    } catch (error) {
      toast.error(message(error));
    } finally {
      setSaving(false);
    }
  };
  const copy = (text: string) =>
    void navigator.clipboard.writeText(text).then(
      () => toast.success(t('templates.copied', { text })),
      () => toast.error(t('failed')),
    );

  return (
    <Form {...props} read={() => (file ? { file } : props.template && {})}>
      <div className="space-y-1.5">
        <Label htmlFor={id}>{t(props.template ? 'templates.newFile' : 'templates.file')}</Label>
        <Input
          id={id}
          type="file"
          accept=".docx"
          className="file:text-foreground"
          aria-describedby={`${id}-hint`}
          onChange={(event) => setFile(event.target.files?.[0])}
        />
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {t('templates.fileHint')}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="max-sm:min-h-11"
          disabled={saving}
          onClick={() => void starter()}
        >
          <Download aria-hidden className="h-4 w-4" />
          {t('templates.starter')}
        </Button>
      </div>
      <div className="space-y-1.5">
        <p className="text-sm font-medium">{t('templates.copyFields')}</p>
        <Fields widget={props.widget} onPick={copy} />
        <dl className="grid gap-x-3 gap-y-1 text-xs text-muted-foreground sm:grid-cols-[auto_1fr]">
          {(['row', 'group', 'sum', 'code', 'all'] as const).map((one) => (
            <div key={one} className="contents">
              <dt className="font-mono text-foreground">
                {withPlaces(t(`templates.how.${one}.write`))}
              </dt>
              <dd>{t(`templates.how.${one}.is`)}</dd>
            </div>
          ))}
        </dl>
      </div>
    </Form>
  );
}

const SIZES = ['columns', 'rows', 'width', 'height', 'top', 'left', 'gapX', 'gapY'] as const;

export function LabelsForm(props: FormProps) {
  const fields = useTemplateFields(props.widget);
  if (fields.isPending) return <Skeleton className="h-40 w-full" />;
  return <LoadedLabelsForm {...props} fields={fields.data ?? []} />;
}

function LoadedLabelsForm({ fields, ...props }: FormProps & { fields: string[] }) {
  const { t } = useTranslation('exports');
  const [labels, setLabels] = useState(() => props.template?.labels ?? newLabels(fields));
  const [custom, setCustom] = useState(() => sheetOf(labels) === 'custom');
  const [text, setText] = useState(labels.lines.join('\n'));
  const lines = useRef<HTMLTextAreaElement>(null);
  const id = useId();
  const change = (some: Partial<Labels>) => setLabels((now) => ({ ...now, ...some }));
  const known = fields.map((field) => ({ value: field, label: field }));
  const gone = (field: string | undefined) =>
    field && !fields.includes(field) ? [{ value: field, label: field }] : [];
  const written = text.split('\n').filter((line) => line.trim());
  const isBlank = written.length === 0 && !labels.code;
  const isInside = fits(labels);

  const insert = (place: string) => {
    const at = lines.current?.selectionStart ?? text.length;
    const next = text.slice(0, at) + place + text.slice(lines.current?.selectionEnd ?? at);
    setText(next);
    requestAnimationFrame(() => {
      lines.current?.focus();
      lines.current?.setSelectionRange(at + place.length, at + place.length);
    });
  };

  return (
    <Form
      {...props}
      read={() => (isBlank || !isInside ? null : { labels: { ...labels, lines: written } })}
    >
      <ChoiceField
        label={t('templates.sheet')}
        value={custom ? 'custom' : sheetOf(labels)}
        options={[...Object.keys(SHEETS), 'custom'].map((value) => ({
          value,
          label: t(`templates.sheets.${value}`),
        }))}
        onChange={(value) => {
          setCustom(value === 'custom');
          if (SHEETS[value]) change(SHEETS[value]);
        }}
      />
      {custom && (
        <fieldset className="space-y-3">
          <legend className="sr-only">{t('templates.measures')}</legend>
          <ChoiceField
            label={t('templates.paper')}
            value={labels.paper}
            options={(['a4', 'letter', 'roll'] as const).map((value) => ({
              value,
              label: t(`templates.papers.${value}`),
            }))}
            onChange={(paper) => change({ paper })}
          />
          <div className="grid grid-cols-2 items-end gap-3 sm:grid-cols-4">
            {(labels.paper === 'roll' ? (['width', 'height'] as const) : SIZES).map((size) => (
              <NumberField
                key={size}
                label={t(`templates.sizes.${size}`)}
                min={0}
                value={labels[size]}
                onChange={(value) => change({ [size]: value ?? 0 })}
              />
            ))}
          </div>
        </fieldset>
      )}
      {!isInside && (
        <p role="alert" className="text-sm text-destructive">
          {t('templates.reasons.does_not_fit')}
        </p>
      )}
      <div className="space-y-1.5">
        <Label htmlFor={id}>{t('templates.lines')}</Label>
        <textarea
          ref={lines}
          id={id}
          rows={4}
          value={text}
          aria-describedby={`${id}-hint`}
          onChange={(event) => setText(event.target.value)}
          className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        />
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {t('templates.linesHint')}
        </p>
        <Fields widget={props.widget} onPick={insert} />
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <ChoiceField
          label={t('templates.code')}
          value={labels.code ?? ''}
          options={(['', 'qr', 'barcode'] as const).map((value) => ({
            value,
            label: t(`templates.codes.${value || 'none'}`),
          }))}
          onChange={(code) =>
            change(code ? { code, of: labels.of ?? fields[0] } : { code: undefined, of: undefined })
          }
        />
        {labels.code && (
          <ChoiceField
            label={t('templates.of')}
            value={labels.of ?? ''}
            options={[...known, ...gone(labels.of)]}
            onChange={(of) => change({ of })}
          />
        )}
        <ChoiceField
          label={t('templates.copies')}
          value={labels.copies ?? ''}
          options={[{ value: '', label: t('templates.oneCopy') }, ...known, ...gone(labels.copies)]}
          onChange={(copies) => change({ copies: copies || undefined })}
        />
        <TextSize value={labels.size} onChange={(size) => change({ size })} />
      </div>
      <SwitchField
        label={t('templates.center')}
        value={labels.center}
        onChange={(center) => change({ center })}
      />
      <SwitchField
        label={t('templates.border')}
        value={labels.border}
        onChange={(border) => change({ border })}
      />
    </Form>
  );
}

function TextSize({ value, onChange }: { value: number; onChange: (size: number) => void }) {
  const { t } = useTranslation('exports');
  return (
    <NumberField
      label={t('templates.size')}
      min={4}
      max={72}
      value={value}
      onChange={(size) => onChange(size ?? 9)}
    />
  );
}
