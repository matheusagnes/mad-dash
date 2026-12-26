import { BriefcaseBusiness, LayoutTemplate, Plus, Search, Table2 } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { CustomerMark } from './CustomerMark';
import { problemOf } from './problem';
import { useCreateCustomer, useCustomers } from './queries';

export function CustomersPage() {
  const { t } = useTranslation('customers');
  const { role, isAdmin } = useCurrentRole();
  const customers = useCustomers(role !== null);
  const [search, setSearch] = useState('');
  const [withArchived, setWithArchived] = useState(false);
  const [creating, setCreating] = useState(false);

  const all = customers.data ?? [];
  const hasArchived = all.some((customer) => customer.archivedAt !== null);
  const term = search.trim().toLocaleLowerCase();
  const shown = all.filter(
    (customer) =>
      (withArchived || customer.archivedAt === null) &&
      customer.name.toLocaleLowerCase().includes(term),
  );
  const create = isAdmin && (
    <Button onClick={() => setCreating(true)}>
      <Plus aria-hidden className="h-4 w-4" /> {t('new')}
    </Button>
  );

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-6">
      <header className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-bold">{t('title')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            {t(isAdmin ? 'subtitle' : 'subtitleTeam')}
          </p>
        </div>
        {all.length > 0 && (
          <Button asChild variant="outline">
            <Link to="/customers/overview">
              <Table2 aria-hidden className="h-4 w-4" /> {t('overview.title')}
            </Link>
          </Button>
        )}
        {all.length > 0 && role !== 'viewer' && (
          <Button asChild variant="outline">
            <Link to="/customers/templates">
              <LayoutTemplate aria-hidden className="h-4 w-4" /> {t('templates:title')}
            </Link>
          </Button>
        )}
        {all.length > 0 && create}
      </header>

      {customers.isPending && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2].map((key) => (
            <Skeleton key={key} className="h-32" />
          ))}
        </div>
      )}
      {customers.isError && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {t('failed')}
          <Button variant="outline" size="sm" onClick={() => void customers.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {customers.isSuccess && all.length === 0 && (
        <EmptyState
          icon={BriefcaseBusiness}
          title={t(isAdmin ? 'empty' : 'emptyTeam')}
          description={isAdmin ? t('emptyHint') : undefined}
          action={create}
        />
      )}

      {all.length > 0 && (
        <>
          <div className="flex flex-wrap items-center gap-4">
            <div className="relative w-full sm:w-64">
              <Search
                aria-hidden
                className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
              />
              <Input
                type="search"
                className="pl-8"
                aria-label={t('search')}
                placeholder={t('search')}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
            </div>
            {hasArchived && (
              <label className="flex min-h-11 items-center gap-2 text-sm">
                <Switch checked={withArchived} onCheckedChange={setWithArchived} />
                {t('showArchived')}
              </label>
            )}
          </div>
          {shown.length === 0 && (
            <p className="rounded-lg border border-dashed border-border p-6 text-center text-sm text-muted-foreground">
              {t('nothingFound')}
            </p>
          )}
          <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {shown.map((customer) => (
              <li key={customer.ulid} className="min-w-0">
                <Link
                  to={`/customers/${customer.ulid}`}
                  className="flex h-full flex-col gap-3 rounded-xl border border-border bg-card p-4 transition-colors hover:border-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <span className="flex items-center gap-3">
                    <CustomerMark customer={customer} />
                    <span className="min-w-0 flex-1 truncate font-semibold" title={customer.name}>
                      {customer.name}
                    </span>
                    {customer.archivedAt !== null && (
                      <Badge variant="outline">{t('archived')}</Badge>
                    )}
                  </span>
                  <span className="text-sm text-muted-foreground">
                    {t('counts.dashboards', { count: customer.counts.dashboards })} ·{' '}
                    {t('counts.dataSources', { count: customer.counts.dataSources })}
                  </span>
                  <span className="text-sm text-muted-foreground">
                    {t('counts.team', { count: customer.team.length })} ·{' '}
                    {t('counts.people', { count: customer.people.length })}
                  </span>
                  {customer.archivedAt === null && customer.waiting > 0 && (
                    <span className="text-sm font-medium">
                      {t('counts.waiting', { count: customer.waiting })}
                    </span>
                  )}
                </Link>
              </li>
            ))}
          </ul>
        </>
      )}
      <NewCustomer isOpen={creating} onClose={() => setCreating(false)} />
    </div>
  );
}

function NewCustomer({ isOpen, onClose }: { isOpen: boolean; onClose: () => void }) {
  const { t } = useTranslation('customers');
  const navigate = useNavigate();
  const create = useCreateCustomer();
  const [name, setName] = useState('');
  const close = () => {
    setName('');
    create.reset();
    onClose();
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (name.trim() === '' || create.isPending) return;
    create.mutate(
      { name: name.trim() },
      {
        onSuccess: (customer) => {
          close();
          void navigate(`/customers/${customer.ulid}`);
        },
      },
    );
  };
  return (
    <Dialog open={isOpen} onOpenChange={(open) => !open && !create.isPending && close()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('new')}</DialogTitle>
          <DialogDescription>{t('newHint')}</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="customer-name">{t('name')}</Label>
            <Input
              id="customer-name"
              autoFocus
              required
              maxLength={100}
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </div>
          {create.isError && (
            <p role="alert" className="text-sm text-destructive">
              {problemOf(create.error, t)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={create.isPending} onClick={close}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={name.trim() === '' || create.isPending}>
              {t('common:create')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
