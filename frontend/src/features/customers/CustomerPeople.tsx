import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  useInvitations,
  useResendInvitation,
  useRevokeInvitation,
} from '@/features/organization/queries';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { type CustomerDetail, customersApi } from './api';
import { PersonName } from './CustomerTeam';
import { problemOf } from './problem';
import { useCustomerChange } from './queries';
import { Section } from './Section';

interface Props {
  customer: CustomerDetail;
  canEdit: boolean;
  canInvite: boolean;
}

/** The people of the customer itself, who only read. */
export function CustomerPeople({ customer, canEdit, canInvite }: Props) {
  const { t } = useTranslation('customers');
  const remove = useCustomerChange(customer.ulid, (person: string) =>
    customersApi.removePerson(customer.ulid, person),
  );
  return (
    <Section title={t('people.title')} hint={t('people.hint')}>
      {canInvite && <Invite customer={customer} />}
      {customer.people.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border p-4 text-sm text-muted-foreground">
          {t('people.empty')}
        </p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {customer.people.map((person) => (
            <li key={person.ulid} className="flex items-center gap-3 px-4 py-3">
              <span className="min-w-0 flex-1">
                <PersonName person={person} />
              </span>
              {canEdit && (
                <Button
                  size="sm"
                  variant="ghost"
                  className="text-destructive hover:text-destructive"
                  disabled={remove.isPending}
                  aria-label={t('people.removeNamed', { name: person.name })}
                  onClick={() =>
                    remove.mutate(person.ulid, {
                      onSuccess: () => toast.success(t('done.removePerson', { name: person.name })),
                      onError: (error) => toast.error(problemOf(error, t)),
                    })
                  }
                >
                  {t('people.remove')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {canEdit && <Invited customer={customer} />}
    </Section>
  );
}

function Invite({ customer }: { customer: CustomerDetail }) {
  const { t } = useTranslation('customers');
  const id = useId();
  const [email, setEmail] = useState('');
  const invite = useCustomerChange(customer.ulid, (address: string) =>
    customersApi.invite(customer.ulid, address),
  );
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const address = email.trim();
    if (address === '' || invite.isPending) return;
    invite.mutate(address, {
      onSuccess: (invitation) => {
        setEmail('');
        toast.success(t(invitation ? 'done.invite' : 'done.added', { email: address }));
      },
    });
  };
  return (
    <form className="flex flex-col gap-1.5" onSubmit={submit}>
      <Label htmlFor={id}>{t('people.email')}</Label>
      <div className="flex flex-wrap gap-2">
        <Input
          id={id}
          type="email"
          required
          maxLength={255}
          autoComplete="off"
          className="min-w-0 flex-1 basis-56"
          value={email}
          onChange={(event) => {
            setEmail(event.target.value);
            invite.reset();
          }}
        />
        <Button type="submit" disabled={email.trim() === '' || invite.isPending}>
          {t('people.invite')}
        </Button>
      </div>
      {invite.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(invite.error, t)}
        </p>
      )}
    </form>
  );
}

function Invited({ customer }: { customer: CustomerDetail }) {
  const { t, i18n } = useTranslation('customers');
  const invitations = useInvitations();
  const resend = useResendInvitation();
  const revoke = useRevokeInvitation();
  const waiting = invitations.data?.filter((one) => one.customer?.ulid === customer.ulid) ?? [];
  if (waiting.length === 0) return null;
  const failed = (error: unknown) => toast.error(problemOf(error, t));
  return (
    <div className="flex flex-col gap-2">
      <h3 className="text-sm font-medium">{t('people.invited')}</h3>
      <ul className="divide-y divide-border rounded-lg border border-border">
        {waiting.map(({ ulid, email, expiresAt }) => (
          <li key={ulid} className="flex flex-wrap items-center gap-2 px-4 py-3">
            <span className="min-w-0 flex-1 basis-48">
              <span className="block truncate text-sm">{email}</span>
              {expiresAt && (
                <span className="block text-xs text-muted-foreground">
                  {t('common:settings.invitations.expiresOn', {
                    date: new Date(expiresAt).toLocaleDateString(i18n.language),
                  })}
                </span>
              )}
            </span>
            <Button
              size="sm"
              variant="outline"
              disabled={resend.isPending}
              aria-label={t('people.resendTo', { email })}
              onClick={() =>
                resend.mutate(ulid, {
                  onSuccess: () => toast.success(t('done.invite', { email })),
                  onError: failed,
                })
              }
            >
              {t('common:settings.invitations.resend')}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              className="text-destructive hover:text-destructive"
              disabled={revoke.isPending}
              aria-label={t('people.revokeTo', { email })}
              onClick={() => revoke.mutate(ulid, { onError: failed })}
            >
              {t('common:settings.invitations.revoke')}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  );
}
