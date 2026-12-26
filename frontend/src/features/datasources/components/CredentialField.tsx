/**
 * A secret that comes in a file: the JSON of a service account, or a private key.
 *
 * It is masked once it is loaded. What was pasted is a live secret in a textarea; after it is
 * read the field collapses to its size, so nobody reads it over a shoulder, in the DOM or in a
 * recording of the screen.
 */
import { FileUp, X } from 'lucide-react';
import { useRef } from 'react';
import type { UseFormReturn } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/shared/ui/form';
import type { ConnectionFormValues } from '../schemas';
import type { DataSource } from '../types';

/** A textarea for what comes in a file. */
export const FILE_AREA =
  'w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** Bytes as a human size, so a cost cap reads as "20 GB", not "21474836480". */
export function humanBytes(bytes: number): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let value = Math.max(0, bytes);
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const rounded = value >= 10 || unit === 0 ? Math.round(value) : Math.round(value * 10) / 10;
  return `${rounded} ${units[unit]}`;
}

interface FileButtonProps {
  label: string;
  accept: string;
  onRead: (text: string) => void;
}

export function FileButton({ label, accept, onRead }: FileButtonProps) {
  const input = useRef<HTMLInputElement>(null);
  const read = async (file: File | undefined) => {
    if (!file) return;
    onRead(await file.text());
    // Let the same file be chosen again after a "clear".
    if (input.current) input.current.value = '';
  };

  return (
    <div className="flex items-center gap-2">
      <Button type="button" variant="outline" size="sm" onClick={() => input.current?.click()}>
        <FileUp aria-hidden className="h-4 w-4" />
        {label}
      </Button>
      <input
        ref={input}
        type="file"
        className="sr-only"
        tabIndex={-1}
        aria-label={label}
        accept={accept}
        onChange={(event) => void read(event.target.files?.[0])}
      />
    </div>
  );
}

interface Props {
  form: UseFormReturn<ConnectionFormValues>;
  dataSource?: DataSource;
  label: string;
  hint: string;
  placeholder: string;
  accept: string;
}

export function CredentialField({ form, dataSource, label, hint, placeholder, accept }: Props) {
  const { t } = useTranslation('connections');
  const load = (text: string) =>
    form.setValue('credentials', text, { shouldDirty: true, shouldValidate: true });

  return (
    <FormField
      control={form.control}
      name="credentials"
      render={({ field }) => {
        const loaded = field.value.trim() !== '';
        const stored = dataSource?.hasCredentials === true && !loaded;
        return (
          <FormItem>
            <FormLabel>{label}</FormLabel>
            {loaded ? (
              <div className="flex items-center justify-between gap-3 rounded-md border border-border bg-muted/40 px-3 py-2">
                <span className="truncate text-sm text-foreground">
                  {t('form.credentialLoaded', { size: humanBytes(field.value.length) })}
                </span>
                <Button type="button" variant="ghost" size="sm" onClick={() => load('')}>
                  <X aria-hidden className="h-4 w-4" />
                  {t('form.credentialClear')}
                </Button>
              </div>
            ) : (
              <>
                <FormControl>
                  <textarea
                    rows={4}
                    spellCheck={false}
                    placeholder={stored ? t('form.credentialSaved') : placeholder}
                    className={FILE_AREA}
                    {...field}
                  />
                </FormControl>
                <FileButton label={t('form.credentialUpload')} accept={accept} onRead={load} />
              </>
            )}
            <FormDescription>{stored ? t('form.credentialKeepHint') : hint}</FormDescription>
            <FormMessage />
          </FormItem>
        );
      }}
    />
  );
}
