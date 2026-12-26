/** Whether a connection enters with a password or as the machine that mad-dash runs on. */
import { useWatch, type UseFormReturn } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/shared/ui/form';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { useIdentityHosts } from '../queries';
import type { ConnectionFormValues } from '../schemas';
import { hasSslModes, identitiesOf, sslUses, type CloudIdentity } from '../types';

export function IdentityField({ form }: { form: UseFormReturn<ConnectionFormValues> }) {
  const { t } = useTranslation('connections');
  const { isAdmin } = useCurrentRole();
  const [engine, identity] = useWatch({ control: form.control, name: ['engine', 'identity'] });
  const clouds = identitiesOf(engine);
  const hosts = useIdentityHosts(isAdmin && clouds.length > 0).data?.hosts ?? [];
  if (clouds.length === 0 || (identity === '' && hosts.length === 0)) return null;

  const choose = (next: CloudIdentity | '') => {
    form.setValue('identity', next, { shouldDirty: true });
    if (next !== '' && hasSslModes(engine) && !sslUses(form.getValues('sslMode')).authority) {
      form.setValue('sslMode', 'verify-full', { shouldDirty: true });
    }
  };

  return (
    <FormField
      control={form.control}
      name="identity"
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t('fields.identity')}</FormLabel>
          <Select
            value={field.value || 'password'}
            disabled={!isAdmin}
            onValueChange={(value) => choose(value === 'password' ? '' : (value as CloudIdentity))}
          >
            <FormControl>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
            </FormControl>
            <SelectContent>
              <SelectItem value="password">
                {t(engine === 'bigquery' ? 'identities.key' : 'identities.password')}
              </SelectItem>
              {clouds.map((cloud) => (
                <SelectItem key={cloud} value={cloud}>
                  {t(`identities.${cloud}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {identity !== '' && (
            <FormDescription className="break-words">
              {t('form.identityHint')}
              {hosts.length > 0 && ` ${t('form.identityHosts', { hosts: hosts.join(', ') })}`}
            </FormDescription>
          )}
          <FormMessage />
        </FormItem>
      )}
    />
  );
}
