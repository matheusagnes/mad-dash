/** How the connection to PostgreSQL, Redshift, MySQL, Oracle and MongoDB is encrypted, and with which certificates. */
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import type { ConnectionFormValues } from '../schemas';
import { sslModesOf, sslUses, type DataSource } from '../types';
import { CredentialField, FILE_AREA, FileButton } from './CredentialField';

const PEM = '.pem,.crt,.cer,.key,.txt';

interface Props {
  form: UseFormReturn<ConnectionFormValues>;
  dataSource?: DataSource;
}

export function SslFields({ form, dataSource }: Props) {
  const { t } = useTranslation('connections');
  const [engine, mode, certificate] = useWatch({
    control: form.control,
    name: ['engine', 'sslMode', 'sslCert'],
  });
  const uses = sslUses(mode);

  const pem = (name: 'sslCa' | 'sslCert', label: string, hint: string) => (
    <FormField
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <FormControl>
            <textarea
              rows={4}
              spellCheck={false}
              placeholder="-----BEGIN CERTIFICATE-----"
              className={FILE_AREA}
              {...field}
            />
          </FormControl>
          <FileButton
            label={t('form.sslFile')}
            accept={PEM}
            onRead={(text) =>
              form.setValue(name, text, { shouldDirty: true, shouldValidate: true })
            }
          />
          <FormDescription>{hint}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  );

  return (
    <div className="flex flex-col gap-4 rounded-md border border-border p-3">
      <FormField
        control={form.control}
        name="sslMode"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('fields.sslMode')}</FormLabel>
            <Select value={field.value} onValueChange={field.onChange}>
              <FormControl>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                {sslModesOf(engine).map((one) => (
                  <SelectItem key={one} value={one}>
                    {t(`sslModes.${one}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FormDescription>{t(`sslModeHints.${mode}`)}</FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      {uses.authority && pem('sslCa', t('fields.sslCa'), t('form.sslCaHint'))}
      {uses.certificate && pem('sslCert', t('fields.sslCert'), t('form.sslCertHint'))}
      {uses.certificate && certificate.trim() !== '' && (
        <CredentialField
          form={form}
          dataSource={dataSource}
          label={t('fields.sslKey')}
          hint={t('form.sslKeyHint')}
          placeholder="-----BEGIN PRIVATE KEY-----"
          accept={PEM}
        />
      )}
    </div>
  );
}
