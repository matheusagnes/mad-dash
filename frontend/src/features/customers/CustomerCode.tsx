import { type FormEvent, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { type CustomerDetail, customersApi } from './api';
import { problemOf } from './problem';
import { useCustomerChange } from './queries';
import { Section } from './Section';

/** How the systems of the organization know the customer. */
export function CustomerCode({ customer }: { customer: CustomerDetail }) {
  const { t } = useTranslation('customers');
  const [code, setCode] = useState(customer.code ?? '');
  const save = useCustomerChange(customer.ulid, (next: string) =>
    customersApi.update(customer.ulid, { code: next || null }),
  );
  const isSame = code.trim() === (customer.code ?? '');
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!isSame && !save.isPending) save.mutate(code.trim());
  };
  return (
    <Section title={t('code')} hint={t('codeHint')}>
      <form className="flex flex-wrap items-center gap-2" onSubmit={submit}>
        <Input
          className="w-full sm:w-64"
          aria-label={t('code')}
          maxLength={120}
          value={code}
          onChange={(event) => setCode(event.target.value)}
        />
        <Button type="submit" variant="outline" disabled={isSame || save.isPending}>
          {t('common:save')}
        </Button>
      </form>
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(save.error, t)}
        </p>
      )}
    </Section>
  );
}
