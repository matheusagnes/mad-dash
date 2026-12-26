/** What only one engine asks for, next to the host and the login that they all have. */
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import type { ConnectionFormValues } from '../schemas';
import type { Engine } from '../types';

interface Props {
  form: UseFormReturn<ConnectionFormValues>;
  engine: Engine;
}

export function EngineFields({ form, engine }: Props) {
  const { t } = useTranslation('connections');

  const text = (name: 'schema' | 'role' | 'authDatabase', label: string, hint: string) => (
    <FormField
      key={name} // the one of another engine would keep its choices
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <FormControl>
            <Input {...field} />
          </FormControl>
          <FormDescription>{hint}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  );

  const choice = (
    name: 'nameType' | 'charset' | 'addressType',
    label: string,
    hint: string,
    options: Record<string, string>,
  ) => (
    <FormField
      key={name} // the one of another engine would keep its choices
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <Select value={field.value} onValueChange={field.onChange}>
            <FormControl>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
            </FormControl>
            <SelectContent>
              {Object.entries(options).map(([value, shown]) => (
                <SelectItem key={value} value={value}>
                  {shown}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <FormDescription>{hint}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  );

  switch (engine) {
    case 'pgsql':
    case 'redshift':
    case 'vertica':
      return text('schema', t('fields.schema'), t('form.postgresSchemaHint'));
    case 'oracle':
      return (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {choice('nameType', t('fields.nameType'), t('form.nameTypeHint'), {
            service: t('form.oracleService'),
            sid: t('form.oracleSid'),
          })}
          {text('schema', t('fields.schema'), t('form.oracleSchemaHint'))}
        </div>
      );
    case 'firebird':
      return (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {choice('charset', t('fields.charset'), t('form.charsetHint'), {
            auto: t('form.charsetAuto'),
            UTF8: 'UTF-8',
            WIN1252: 'Windows-1252',
            ISO8859_1: 'ISO 8859-1',
          })}
          {text('role', t('fields.role'), t('form.firebirdRoleHint'))}
        </div>
      );
    case 'trino':
      return text('schema', t('fields.schema'), t('form.trinoSchemaHint'));
    case 'mongodb':
      return (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {choice('addressType', t('fields.addressType'), t('form.addressTypeHint'), {
            server: t('form.addressServer'),
            srv: 'mongodb+srv',
          })}
          {text('authDatabase', t('fields.authDatabase'), t('form.authDatabaseHint'))}
        </div>
      );
    default:
      return null;
  }
}
