import { ArrowLeft } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { CollectionDialog } from '@/features/collections/components/CollectionDialog';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { type CustomerDetail, type CustomerName, customersApi } from './api';
import { CustomerCode } from './CustomerCode';
import { CustomerLook } from './CustomerLook';
import { CustomerLogo, CustomerMark } from './CustomerMark';
import { CustomerPeople } from './CustomerPeople';
import { CustomerTeam } from './CustomerTeam';
import { PausedDeliveries } from './PausedDeliveries';
import { problemOf } from './problem';
import { useCustomer, useCustomerChange, useDeleteCustomer } from './queries';
import { Section } from './Section';

export function CustomerPage() {
  const { t } = useTranslation('customers');
  const { ulid = '' } = useParams();
  const customer = useCustomer(ulid);

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6">
      <Button asChild variant="ghost" size="sm" className="self-start">
        <Link to="/customers">
          <ArrowLeft aria-hidden className="h-4 w-4" /> {t('title')}
        </Link>
      </Button>
      {customer.isPending && (
        <>
          <Skeleton className="h-12 w-72" />
          <Skeleton className="h-48" />
          <Skeleton className="h-48" />
        </>
      )}
      {customer.isError && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {customer.error instanceof ApiError && customer.error.status === 404
            ? t('notFound')
            : t('failedOne')}
          <Button variant="outline" size="sm" onClick={() => void customer.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {customer.isSuccess && <Detail key={ulid} customer={customer.data} />}
    </div>
  );
}

type Question = 'archive' | 'remove';

function Detail({ customer }: { customer: CustomerDetail }) {
  const { t, i18n } = useTranslation('customers');
  const { role, isAdmin } = useCurrentRole();
  const navigate = useNavigate();
  const [asking, setAsking] = useState<Question | null>(null);
  const [filing, setFiling] = useState(false);
  const archive = useCustomerChange(customer.ulid, () => customersApi.archive(customer.ulid));
  const reopen = useCustomerChange(customer.ulid, () => customersApi.reopen(customer.ulid));
  const remove = useDeleteCustomer(customer.ulid);

  const isArchived = customer.archivedAt !== null;
  const isEmpty = customer.collections.length === 0 && customer.dataSources.length === 0;
  const isBusy = archive.isPending || reopen.isPending || remove.isPending;
  const canCreate = role !== null && role !== 'viewer' && !isArchived;
  const failed = (error: unknown) => toast.error(problemOf(error, t));

  const answer = (question: Question) => {
    if (question === 'archive') {
      archive.mutate(undefined, {
        onSuccess: () => toast.success(t('done.archive')),
        onError: failed,
      });
      return;
    }
    remove.mutate(undefined, {
      onSuccess: () => {
        toast.success(t('done.remove'));
        void navigate('/customers');
      },
      onError: failed,
    });
  };

  return (
    <>
      <header className="flex flex-wrap items-center gap-3">
        <CustomerMark customer={customer} />
        <div className="min-w-0 flex-1 basis-56">
          <h1 className="flex flex-wrap items-center gap-2 break-words text-xl font-bold">
            {customer.name}
            {isArchived && <Badge variant="outline">{t('archived')}</Badge>}
          </h1>
          {isArchived && (
            <p className="text-sm text-muted-foreground">
              {t('archivedOn', {
                date: new Date(customer.archivedAt as string).toLocaleDateString(i18n.language),
              })}
            </p>
          )}
        </div>
        <CustomerLogo customer={customer} />
        {isAdmin && (
          <div className="flex gap-2">
            {isArchived ? (
              <Button
                variant="outline"
                size="sm"
                disabled={isBusy}
                onClick={() =>
                  reopen.mutate(undefined, {
                    onSuccess: () => toast.success(t('done.reopen')),
                    onError: failed,
                  })
                }
              >
                {t('reopen')}
              </Button>
            ) : (
              <Button
                variant="outline"
                size="sm"
                disabled={isBusy}
                onClick={() => setAsking('archive')}
              >
                {t('archive')}
              </Button>
            )}
            {isEmpty && (
              <Button
                variant="ghost"
                size="sm"
                className="text-destructive hover:text-destructive"
                disabled={isBusy}
                onClick={() => setAsking('remove')}
              >
                {t('common:delete')}
              </Button>
            )}
          </div>
        )}
      </header>

      {isArchived && (
        <p role="status" className="rounded-lg border border-border bg-muted/40 p-3 text-sm">
          {t('archivedHint')}
        </p>
      )}
      {isAdmin && !isArchived && customer.paused.length > 0 && (
        <PausedDeliveries customer={customer} />
      )}

      <Section title={t('content.title')} hint={t('content.hint')}>
        <Names
          label={t('content.collections')}
          none={t('content.noCollections')}
          names={customer.collections}
          to={(name) => `/dashboards?collection=${name.ulid}`}
          action={
            canCreate && (
              <Button variant="outline" size="sm" onClick={() => setFiling(true)}>
                {t('content.newCollection')}
              </Button>
            )
          }
        />
        <Names
          label={t('content.dataSources')}
          none={t('content.noDataSources')}
          names={customer.dataSources}
          to={(name) => `/connections/${name.ulid}`}
          action={
            canCreate && (
              <Button asChild variant="outline" size="sm">
                <Link to={`/connections/new?customer=${customer.ulid}`}>
                  {t('content.newDataSource')}
                </Link>
              </Button>
            )
          }
        />
        <p className="text-xs text-muted-foreground">{t('content.shared')}</p>
      </Section>
      {isAdmin && <CustomerCode key={customer.code} customer={customer} />}
      <CustomerTeam customer={customer} canEdit={isAdmin} />
      <CustomerPeople customer={customer} canEdit={isAdmin} canInvite={isAdmin && !isArchived} />
      {isAdmin && <CustomerLook customer={customer} />}

      <CollectionDialog
        open={filing}
        onOpenChange={(open) => setFiling(open)}
        customer={customer.ulid}
      />
      <AlertDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t(asking === 'remove' ? 'ask.remove' : 'ask.archive', { name: customer.name })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(asking === 'remove' ? 'ask.removeHint' : 'ask.archiveHint')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => asking && answer(asking)}
            >
              {t(asking === 'remove' ? 'common:delete' : 'archive')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}

function Names({
  label,
  none,
  names,
  to,
  action,
}: {
  label: string;
  none: string;
  names: CustomerName[];
  to: (name: CustomerName) => string;
  action: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-4">
      <div className="min-w-0 flex-1 basis-56">
        <h3 className="text-sm font-medium">{label}</h3>
        {names.length === 0 ? (
          <p className="text-sm text-muted-foreground">{none}</p>
        ) : (
          <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
            {names.map((name) => (
              <li key={name.ulid} className="min-w-0">
                <Link
                  to={to(name)}
                  className="break-words rounded text-sm text-primary underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {name.name}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </div>
      {action}
    </div>
  );
}
