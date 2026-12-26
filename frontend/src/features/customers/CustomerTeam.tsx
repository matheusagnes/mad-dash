import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useOrganizationMembers } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { type CustomerDetail, type CustomerPerson, customersApi } from './api';
import { problemOf } from './problem';
import { useCustomerChange } from './queries';
import { Section } from './Section';

export function CustomerTeam({
  customer,
  canEdit,
}: {
  customer: CustomerDetail;
  canEdit: boolean;
}) {
  const { t } = useTranslation('customers');
  const [editing, setEditing] = useState(false);
  return (
    <Section
      title={t('team.title')}
      hint={t('team.hint')}
      action={
        canEdit && (
          <Button variant="outline" size="sm" onClick={() => setEditing(true)}>
            {t('team.choose')}
          </Button>
        )
      }
    >
      {customer.team.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border p-4 text-sm text-muted-foreground">
          {t('team.empty')}
        </p>
      ) : (
        <People people={customer.team} />
      )}
      {editing && <TeamDialog customer={customer} onClose={() => setEditing(false)} />}
    </Section>
  );
}

function People({ people }: { people: CustomerPerson[] }) {
  return (
    <ul className="divide-y divide-border rounded-lg border border-border">
      {people.map((person) => (
        <li key={person.ulid} className="px-4 py-3">
          <PersonName person={person} />
        </li>
      ))}
    </ul>
  );
}

export function PersonName({ person }: { person: CustomerPerson }) {
  return (
    <span className="block min-w-0">
      <span className="block truncate text-sm font-medium">{person.name}</span>
      <span className="block truncate text-xs text-muted-foreground">{person.email}</span>
    </span>
  );
}

function TeamDialog({ customer, onClose }: { customer: CustomerDetail; onClose: () => void }) {
  const { t } = useTranslation('customers');
  const members = useOrganizationMembers();
  const [chosen, setChosen] = useState(customer.team.map((person) => person.ulid));
  const [search, setSearch] = useState('');
  const save = useCustomerChange(customer.ulid, (userIds: string[]) =>
    customersApi.setTeam(customer.ulid, userIds),
  );
  const staff = members.data?.filter((member) => !member.external) ?? [];
  const term = search.trim().toLocaleLowerCase();
  const shown = staff.filter((member) =>
    `${member.name} ${member.email}`.toLocaleLowerCase().includes(term),
  );
  return (
    <Dialog open onOpenChange={(open) => !open && !save.isPending && onClose()}>
      <DialogContent className="flex max-h-[90dvh] flex-col">
        <DialogHeader>
          <DialogTitle>{t('team.dialog', { name: customer.name })}</DialogTitle>
          <DialogDescription>{t('team.dialogHint')}</DialogDescription>
        </DialogHeader>
        <Input
          type="search"
          aria-label={t('team.search')}
          placeholder={t('team.search')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
        {members.isPending && <Skeleton className="h-32" />}
        {members.isError && (
          <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
            {t('team.failed')}
            <Button variant="outline" size="sm" onClick={() => void members.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {members.isSuccess && (
          <ul className="min-h-0 flex-1 divide-y divide-border overflow-y-auto rounded-md border border-border">
            {shown.length === 0 && (
              <li className="p-4 text-sm text-muted-foreground">{t('nothingFound')}</li>
            )}
            {shown.map((member) => (
              <li key={member.ulid}>
                <label className="flex min-h-11 cursor-pointer items-center gap-3 px-3 py-2">
                  <Checkbox
                    checked={chosen.includes(member.ulid)}
                    disabled={save.isPending}
                    onCheckedChange={(isChosen) =>
                      setChosen(
                        isChosen === true
                          ? [...chosen, member.ulid]
                          : chosen.filter((ulid) => ulid !== member.ulid),
                      )
                    }
                  />
                  <span className="min-w-0 flex-1">
                    <PersonName person={member} />
                  </span>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    {t(`common:settings.members.roles.${member.role}`)}
                  </span>
                </label>
              </li>
            ))}
          </ul>
        )}
        {save.isError && (
          <p role="alert" className="text-sm text-destructive">
            {problemOf(save.error, t)}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" disabled={save.isPending} onClick={onClose}>
            {t('common:cancel')}
          </Button>
          <Button
            disabled={!members.isSuccess || save.isPending}
            onClick={() =>
              save.mutate(chosen, {
                onSuccess: () => {
                  toast.success(t('done.team'));
                  onClose();
                },
              })
            }
          >
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
