/** Athena and Databricks: services of a cloud that take a key or a token, typed as a password. */
import { ShieldCheck } from 'lucide-react';
import type { UseFormReturn } from 'react-hook-form';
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

interface Props {
  form: UseFormReturn<ConnectionFormValues>;
  engine: 'athena' | 'databricks';
  /** Present = edit mode; drives the "secret already stored" hint. */
  dataSource?: DataSource;
}

type Name =
  'host' | 'location' | 'database' | 'schema' | 'warehouse' | 'results' | 'username' | 'password';

interface Text {
  name: Name;
  label: string;
  placeholder?: string;
  hint?: string;
}

export function CloudFields({ form, engine, dataSource }: Props) {
  const { t } = useTranslation('connections');

  const fields: Text[] =
    engine === 'athena'
      ? [
          { name: 'location', label: t('fields.region'), placeholder: 'sa-east-1' },
          { name: 'database', label: t('fields.database') },
          {
            name: 'warehouse',
            label: t('fields.workgroup'),
            placeholder: 'primary',
            hint: t('form.workgroupHint'),
          },
          {
            name: 'results',
            label: t('fields.results'),
            placeholder: 's3://…',
            hint: t('form.resultsHint'),
          },
          { name: 'username', label: t('fields.accessKey') },
          { name: 'password', label: t('fields.secretKey') },
        ]
      : [
          {
            name: 'host',
            label: t('fields.workspace'),
            placeholder: 'adb-123.4.azuredatabricks.net',
          },
          {
            name: 'warehouse',
            label: t('fields.sqlWarehouse'),
            placeholder: '1a2b3c4d5e6f7890',
            hint: t('form.sqlWarehouseHint'),
          },
          { name: 'database', label: t('fields.catalog'), placeholder: 'main' },
          { name: 'schema', label: t('fields.schema'), placeholder: 'default' },
          { name: 'username', label: t('fields.clientId'), hint: t('form.clientIdHint') },
          { name: 'password', label: t('fields.token') },
        ];

  return (
    <>
      <p className="flex items-start gap-2 rounded-md border border-border bg-muted/40 p-3 text-xs text-muted-foreground">
        <ShieldCheck aria-hidden className="mt-0.5 h-4 w-4 shrink-0" />
        <span>{t(engine === 'athena' ? 'form.athenaHint' : 'form.databricksHint')}</span>
      </p>
      <div className="grid grid-cols-1 items-start gap-4 sm:grid-cols-2">
        {fields.map(({ name, label, placeholder, hint }) => (
          <FormField
            key={name}
            control={form.control}
            name={name}
            render={({ field }) => {
              const saved = name === 'password' && dataSource?.hasPassword && field.value === '';
              return (
                <FormItem>
                  <FormLabel>{label}</FormLabel>
                  <FormControl>
                    <Input
                      type={name === 'password' ? 'password' : 'text'}
                      autoComplete={name === 'password' ? 'new-password' : 'off'}
                      placeholder={saved ? t('form.secretSaved') : placeholder}
                      {...field}
                    />
                  </FormControl>
                  {(saved || hint) && (
                    <FormDescription>{saved ? t('form.secretKeepHint') : hint}</FormDescription>
                  )}
                  <FormMessage />
                </FormItem>
              );
            }}
          />
        ))}
      </div>
    </>
  );
}
