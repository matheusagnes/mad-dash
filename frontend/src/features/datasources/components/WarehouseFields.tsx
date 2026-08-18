/**
 * Connection fields for the two cloud warehouses (BigQuery, Snowflake).
 *
 * They are their own block rather than more branches inside ConnectionForm
 * because almost nothing is shared: neither has a host:port to reach, neither
 * can be tunnelled over SSH, and both authenticate with a credential FILE
 * instead of a password — a Google service-account JSON, or the RSA private
 * key registered on a Snowflake user.
 *
 * Three things here are load-bearing rather than cosmetic:
 *
 *  - The credential is MASKED once it is loaded. A pasted service-account key
 *    is a live secret sitting in a textarea; after it is read the field
 *    collapses to a size summary with a "clear" action, so it cannot be
 *    shoulder-surfed, copied out of the DOM by an extension, or captured in a
 *    screen recording of the setup flow.
 *  - The BigQuery COST CAP is surfaced, not hidden in a config file. BigQuery
 *    bills scanned bytes, so this is the field that decides whether a careless
 *    dashboard costs cents or four figures; the live size readout exists so a
 *    number typed in bytes reads as "20 GB" before it is saved.
 *  - The read-only note. Unlike every other connector these two have NO
 *    server-side read-only mode, so mad-dash enforces it in the statement
 *    guard for every statement, always — the switch below the block cannot
 *    turn that off, and saying so beats letting someone assume it can.
 */
import { FileUp, ShieldCheck, X } from 'lucide-react';
import { useRef } from 'react';
import { useWatch, type UseFormReturn } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/shared/ui/form';
import { Input } from '@/shared/ui/input';
import type { ConnectionFormValues } from '../schemas';
import type { DataSource } from '../types';

export interface WarehouseFieldsProps {
  form: UseFormReturn<ConnectionFormValues>;
  /** Present = edit mode; drives the "credential already stored" hint. */
  dataSource?: DataSource;
}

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

export function WarehouseFields({ form, dataSource }: WarehouseFieldsProps) {
  const { t } = useTranslation('connections');
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [engine, credentials, maxBytesBilled] = useWatch({
    control: form.control,
    name: ['engine', 'credentials', 'maxBytesBilled'],
  });

  const isBigQuery = engine === 'bigquery';
  const loaded = credentials.trim() !== '';
  const stored = dataSource?.hasCredentials === true && !loaded;

  const readFile = async (file: File | undefined) => {
    if (!file) return;
    const text = await file.text();
    form.setValue('credentials', text, { shouldDirty: true, shouldValidate: true });
    // Let the same file be chosen again after a "clear".
    if (fileInputRef.current) fileInputRef.current.value = '';
  };

  const capBytes = /^\d+$/.test(maxBytesBilled) ? Number(maxBytesBilled) : null;

  return (
    <>
      <p className="flex items-start gap-2 rounded-md border border-border bg-muted/40 p-3 text-xs text-muted-foreground">
        <ShieldCheck aria-hidden className="mt-0.5 h-4 w-4 shrink-0" />
        <span>{t('form.warehouseReadOnlyHint')}</span>
      </p>

      {isBigQuery ? (
        <>
          <div className="grid grid-cols-2 gap-4">
            <FormField
              control={form.control}
              name="projectId"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.projectId')}</FormLabel>
                  <FormControl>
                    <Input placeholder="acme-analytics" autoComplete="off" {...field} />
                  </FormControl>
                  <FormDescription>{t('form.projectIdHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="database"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.dataset')}</FormLabel>
                  <FormControl>
                    <Input placeholder="analytics" autoComplete="off" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          <div className="grid grid-cols-2 gap-4">
            <FormField
              control={form.control}
              name="location"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.location')}</FormLabel>
                  <FormControl>
                    <Input placeholder="US" autoComplete="off" {...field} />
                  </FormControl>
                  <FormDescription>{t('form.locationHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="maxBytesBilled"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.maxBytesBilled')}</FormLabel>
                  <FormControl>
                    <Input inputMode="numeric" placeholder="21474836480" {...field} />
                  </FormControl>
                  <FormDescription>
                    {capBytes === null
                      ? t('form.maxBytesBilledHint')
                      : t('form.maxBytesBilledPreview', { size: humanBytes(capBytes) })}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
        </>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-4">
            <FormField
              control={form.control}
              name="host"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.account')}</FormLabel>
                  <FormControl>
                    <Input placeholder="myorg-myaccount" autoComplete="off" {...field} />
                  </FormControl>
                  <FormDescription>{t('form.accountHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="username"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.username')}</FormLabel>
                  <FormControl>
                    <Input placeholder="MAD_DASH" autoComplete="off" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          <div className="grid grid-cols-2 gap-4">
            <FormField
              control={form.control}
              name="database"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.database')}</FormLabel>
                  <FormControl>
                    <Input placeholder="ANALYTICS" autoComplete="off" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="schema"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.schema')}</FormLabel>
                  <FormControl>
                    <Input placeholder="PUBLIC" autoComplete="off" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          <div className="grid grid-cols-2 gap-4">
            <FormField
              control={form.control}
              name="warehouse"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.warehouse')}</FormLabel>
                  <FormControl>
                    <Input placeholder="BI_WH" autoComplete="off" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="role"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('fields.role')}</FormLabel>
                  <FormControl>
                    <Input placeholder="MAD_DASH_READER" autoComplete="off" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          <p className="text-xs text-muted-foreground">{t('form.snowflakeCaseHint')}</p>
        </>
      )}

      <FormField
        control={form.control}
        name="credentials"
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {isBigQuery ? t('fields.serviceAccount') : t('fields.privateKey')}
            </FormLabel>

            {loaded ? (
              // Masked: the secret is held in form state, never shown again.
              <div className="flex items-center justify-between gap-3 rounded-md border border-border bg-muted/40 px-3 py-2">
                <span className="truncate text-sm text-foreground">
                  {t('form.credentialLoaded', { size: humanBytes(field.value.length) })}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() =>
                    form.setValue('credentials', '', { shouldDirty: true, shouldValidate: true })
                  }
                >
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
                    placeholder={
                      stored
                        ? t('form.credentialSaved')
                        : isBigQuery
                          ? '{ "type": "service_account", … }'
                          : '-----BEGIN PRIVATE KEY-----'
                    }
                    className={cn(
                      'w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs',
                      'placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    )}
                    {...field}
                  />
                </FormControl>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <FileUp aria-hidden className="h-4 w-4" />
                    {t('form.credentialUpload')}
                  </Button>
                  <input
                    ref={fileInputRef}
                    type="file"
                    className="sr-only"
                    aria-label={t('form.credentialUpload')}
                    accept={isBigQuery ? 'application/json,.json' : '.p8,.pem,.key,.txt'}
                    onChange={(event) => void readFile(event.target.files?.[0])}
                  />
                </div>
              </>
            )}

            <FormDescription>
              {stored
                ? t('form.credentialKeepHint')
                : isBigQuery
                  ? t('form.serviceAccountHint')
                  : t('form.privateKeyHint')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      {!isBigQuery && (
        <FormField
          control={form.control}
          name="password"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('fields.keyPassphrase')}</FormLabel>
              <FormControl>
                <Input
                  type="password"
                  autoComplete="new-password"
                  placeholder={
                    dataSource?.hasPassword === true && field.value === ''
                      ? t('form.secretSaved')
                      : undefined
                  }
                  {...field}
                />
              </FormControl>
              <FormDescription>{t('form.keyPassphraseHint')}</FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />
      )}
    </>
  );
}
