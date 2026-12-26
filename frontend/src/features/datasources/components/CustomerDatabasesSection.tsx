import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type SharedRows, brokenRule, sharedRowsOf } from '@/features/customers/api';
import { SharedRowsDialog } from '@/features/customers/SharedRowsDialog';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { Switch } from '@/shared/ui/switch';
import { useCustomerDatabases, useSaveCustomerDatabases } from '../queries';

/**
 * The same models and dashboards for every customer, each one with its own database behind them.
 * Nothing is shown while the organization has no customers.
 */
export function CustomerDatabasesSection({ ulid }: { ulid: string }) {
  const { t } = useTranslation('connections');
  const { t: tErrors } = useTranslation('errors');
  const query = useCustomerDatabases(ulid);
  const save = useSaveCustomerDatabases(ulid);
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [draftOn, setDraftOn] = useState<boolean | null>(null);
  const [opens, setOpens] = useState<SharedRows[] | null>(null);

  if (query.isPending) return <Skeleton className="h-24" />;
  if (query.isError) {
    return (
      <div role="alert" className="flex items-center gap-2 text-sm">
        <span>{t('perCustomer.failed')}</span>
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  const { databases } = query.data;
  if (databases.length === 0 && !query.data.perCustomer) return null;

  const isOn = draftOn ?? query.data.perCustomer;
  const chosenOf = ({ customer, dataSource }: (typeof databases)[number]) =>
    draft[customer.ulid] ?? dataSource?.ulid ?? '';
  const isDirty =
    isOn !== query.data.perCustomer ||
    databases.some((one) => chosenOf(one) !== (one.dataSource?.ulid ?? ''));
  const without = databases.filter((one) => chosenOf(one) === '').length;

  const submit = (confirmShared = false) =>
    save.mutate(
      {
        perCustomer: isOn,
        databases: databases.flatMap((one) => {
          const dataSourceUlid = chosenOf(one);
          return dataSourceUlid ? [{ customerUlid: one.customer.ulid, dataSourceUlid }] : [];
        }),
        ...(confirmShared ? { confirmShared } : {}),
      },
      {
        onSuccess: () => {
          setDraft({});
          setDraftOn(null);
          toast.success(t('perCustomer.saved'));
        },
        onError: (error) => {
          const shared = sharedRowsOf(error);
          if (shared) {
            setOpens(shared);
            return;
          }
          const rule = brokenRule(error, 'databases') ?? brokenRule(error, 'perCustomer');
          const fallback = tErrors(
            error instanceof ApiError ? errorKey(error) : 'http.unexpected',
            {
              defaultValue: tErrors('http.unexpected'),
            },
          );
          toast.error(
            rule ? t(`perCustomer.refused.${rule}`, { defaultValue: fallback }) : fallback,
          );
        },
      },
    );

  return (
    <section
      aria-label={t('perCustomer.title')}
      className="flex flex-col gap-3 rounded-lg border border-border p-4"
    >
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h2 className="text-sm font-semibold">{t('perCustomer.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('perCustomer.hint')}</p>
        </div>
        <Switch aria-label={t('perCustomer.title')} checked={isOn} onCheckedChange={setDraftOn} />
      </div>
      {isOn && (
        <>
          <ul className="divide-y divide-border rounded-md border border-border">
            {databases.map((one) => (
              <li
                key={one.customer.ulid}
                className="flex flex-col gap-1.5 p-3 sm:flex-row sm:items-center sm:gap-3"
              >
                <span className="min-w-0 flex-1 truncate text-sm font-medium">
                  {one.customer.name}
                </span>
                {one.choices.length === 0 && !one.dataSource ? (
                  <span className="text-xs text-muted-foreground">
                    {t('perCustomer.noChoices')}
                  </span>
                ) : (
                  <select
                    aria-label={t('perCustomer.of', { name: one.customer.name })}
                    className="h-9 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:w-64"
                    value={chosenOf(one)}
                    onChange={(event) =>
                      setDraft((now) => ({ ...now, [one.customer.ulid]: event.target.value }))
                    }
                  >
                    <option value="">{t('perCustomer.none')}</option>
                    {one.choices.map((choice) => (
                      <option key={choice.ulid} value={choice.ulid}>
                        {choice.name}
                      </option>
                    ))}
                    {one.dataSource &&
                      !one.choices.some((choice) => choice.ulid === one.dataSource?.ulid) && (
                        <option value={one.dataSource.ulid}>
                          {t('perCustomer.unfit', { name: one.dataSource.name })}
                        </option>
                      )}
                  </select>
                )}
              </li>
            ))}
          </ul>
          {without > 0 && (
            <p role="status" className="text-xs text-muted-foreground">
              {t('perCustomer.without', { count: without })}
            </p>
          )}
        </>
      )}
      {isDirty && (
        <Button className="self-start" size="sm" disabled={save.isPending} onClick={() => submit()}>
          {t('common:save')}
        </Button>
      )}
      <SharedRowsDialog
        opens={opens}
        onClose={() => setOpens(null)}
        onConfirm={() => {
          setOpens(null);
          submit(true);
        }}
      />
    </section>
  );
}
