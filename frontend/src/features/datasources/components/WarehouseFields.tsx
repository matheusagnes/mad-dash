/**
 * Connection fields for the two cloud warehouses (BigQuery, Snowflake).
 *
 * They are their own block rather than more branches inside ConnectionForm
 * because almost nothing is shared: neither has a host:port to reach, neither
 * can be tunnelled over SSH, and both authenticate with a credential FILE
 * instead of a password — a Google service-account JSON, or the RSA private
 * key registered on a Snowflake user.
 *
 * Two things here are load-bearing rather than cosmetic:
 *
 *  - The BigQuery COST CAP is surfaced, not hidden in a config file. BigQuery
 *    bills scanned bytes, so this is the field that decides whether a careless
 *    dashboard costs cents or four figures; the live size readout exists so a
 *    number typed in bytes reads as "20 GB" before it is saved.
 *  - The read-only note. Unlike every other connector these two have NO
 *    server-side read-only mode, so mad-dash enforces it in the statement
 *    guard for every statement, always — the switch below the block cannot
 *    turn that off, and saying so beats letting someone assume it can.
 */
import { ShieldCheck } from 'lucide-react';
import { useWatch, type UseFormReturn } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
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
import { CredentialField, humanBytes } from './CredentialField';

export interface WarehouseFieldsProps {
  form: UseFormReturn<ConnectionFormValues>;
  /** Present = edit mode; drives the "credential already stored" hint. */
  dataSource?: DataSource;
}

export function WarehouseFields({ form, dataSource }: WarehouseFieldsProps) {
  const { t } = useTranslation('connections');

  const [engine, maxBytesBilled, identity] = useWatch({
    control: form.control,
    name: ['engine', 'maxBytesBilled', 'identity'],
  });

  const isBigQuery = engine === 'bigquery';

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

      {identity === '' && (
        <CredentialField
          form={form}
          dataSource={dataSource}
          label={isBigQuery ? t('fields.serviceAccount') : t('fields.privateKey')}
          hint={isBigQuery ? t('form.serviceAccountHint') : t('form.privateKeyHint')}
          placeholder={
            isBigQuery ? '{ "type": "service_account", … }' : '-----BEGIN PRIVATE KEY-----'
          }
          accept={isBigQuery ? 'application/json,.json' : '.p8,.pem,.key,.txt'}
        />
      )}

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
