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

  const text = (name: 'schema' | 'role', label: string, hint: string) => (
    <FormField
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

  switch (engine) {
    case 'oracle':
      return (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <FormField
            control={form.control}
            name="nameType"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('fields.nameType')}</FormLabel>
                <Select value={field.value} onValueChange={field.onChange}>
                  <FormControl>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value="service">{t('form.oracleService')}</SelectItem>
                    <SelectItem value="sid">{t('form.oracleSid')}</SelectItem>
                  </SelectContent>
                </Select>
                <FormDescription>{t('form.nameTypeHint')}</FormDescription>
              </FormItem>
            )}
          />
          {text('schema', t('fields.schema'), t('form.oracleSchemaHint'))}
        </div>
      );
    case 'firebird':
      return text('role', t('fields.role'), t('form.firebirdRoleHint'));
    default:
      return null;
  }
}
