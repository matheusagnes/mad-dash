import { ExternalLink, LayoutTemplate, Pencil } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { ApiError } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import type { CopyOrder, TemplateCustomer, TemplateDetail } from './api';
import { CopiesDialog } from './CopiesDialog';
import { useChooseTemplate, useTemplate } from './queries';

export function TemplatePage() {
  const { t } = useTranslation('templates');
  const { ulid = '' } = useParams();
  const template = useTemplate(ulid);
  if (template.isPending) return <Skeleton className="mx-auto h-64 max-w-5xl" />;
  if (template.isError) {
    const missing = template.error instanceof ApiError && template.error.status === 404;
    return (
      <div role="alert" className="mx-auto flex max-w-5xl flex-wrap items-center gap-3 text-sm">
        {t(missing ? 'notFound' : 'failedOne')}
        {missing ? (
          <Link className="underline" to="/customers/templates">
            {t('title')}
          </Link>
        ) : (
          <Button variant="outline" size="sm" onClick={() => void template.refetch()}>
            {t('common:retry')}
          </Button>
        )}
      </div>
    );
  }
  return <Copies template={template.data} />;
}

function Copies({ template }: { template: TemplateDetail }) {
  const { t } = useTranslation('templates');
  const navigate = useNavigate();
  const choose = useChooseTemplate(template.ulid);
  const [picked, setPicked] = useState<string[]>([]);
  /** What was chosen in this page, by customer and then by the key of the source. */
  const [sources, setSources] = useState<Record<string, Record<string, string>>>({});
  const [collections, setCollections] = useState<Record<string, string>>({});
  const [orders, setOrders] = useState<CopyOrder[] | null>(null);

  const behind = template.customers.filter((one) => one.copy?.behind);
  const chosenFor = (one: TemplateCustomer, key: string) =>
    sources[one.customer.ulid]?.[key] ?? one.sources[key] ?? '';
  const ready = (one: TemplateCustomer) =>
    template.sources.every((source) => chosenFor(one, source.key) !== '');
  const orderOf = (one: TemplateCustomer): CopyOrder => ({
    customerUlid: one.customer.ulid,
    sources: Object.fromEntries(
      template.sources.map((source) => [source.key, chosenFor(one, source.key)]),
    ),
    ...(collections[one.customer.ulid] ? { collectionUlid: collections[one.customer.ulid] } : {}),
  });
  const chosen = template.customers.filter((one) => picked.includes(one.customer.ulid));
  const able = template.customers.filter(ready);
  const all = able.length > 0 && able.every((one) => picked.includes(one.customer.ulid));

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-6">
      <header className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <Link to="/customers/templates" className="text-sm text-muted-foreground hover:underline">
            {t('title')}
          </Link>
          <h1 className="break-words text-xl font-bold">{template.name}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('oneHint')}</p>
        </div>
        {template.permissions.canEdit && (
          <>
            <Button asChild variant="outline">
              <Link to={`/dashboards/${template.ulid}/edit`}>
                <Pencil aria-hidden className="h-4 w-4" /> {t('edit')}
              </Link>
            </Button>
            <Button
              variant="ghost"
              disabled={choose.isPending}
              onClick={() =>
                choose.mutate(false, {
                  onSuccess: () => {
                    toast.success(t('stopped'));
                    void navigate('/customers/templates');
                  },
                  onError: () => toast.error(t('failedAction')),
                })
              }
            >
              {t('stop')}
            </Button>
          </>
        )}
      </header>

      {behind.length > 0 && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border border-primary/40 bg-primary/5 p-4 text-sm">
          <p className="min-w-0 flex-1 basis-64">{t('behind', { count: behind.length })}</p>
          <Button onClick={() => setOrders(behind.map(orderOf))}>
            {t('update', { count: behind.length })}
          </Button>
        </div>
      )}

      {template.customers.length === 0 ? (
        <EmptyState
          icon={LayoutTemplate}
          title={t('noCustomers')}
          action={
            <Button asChild>
              <Link to="/customers">{t('customers:title')}</Link>
            </Button>
          }
        />
      ) : (
        <section className="flex flex-col gap-3">
          <label className="flex min-h-9 items-center gap-3 text-sm">
            <Checkbox
              checked={all}
              onCheckedChange={() => setPicked(all ? [] : able.map((one) => one.customer.ulid))}
            />
            {t('everybody')}
          </label>
          <ul className="divide-y divide-border rounded-lg border border-border bg-card">
            {template.customers.map((one) => (
              <CustomerRow
                key={one.customer.ulid}
                template={template}
                one={one}
                checked={picked.includes(one.customer.ulid)}
                disabled={!ready(one)}
                chosenFor={(key) => chosenFor(one, key)}
                collection={collections[one.customer.ulid] ?? ''}
                onCheck={(checked) =>
                  setPicked(
                    checked
                      ? [...picked, one.customer.ulid]
                      : picked.filter((ulid) => ulid !== one.customer.ulid),
                  )
                }
                onSource={(key, ulid) =>
                  setSources({
                    ...sources,
                    [one.customer.ulid]: { ...sources[one.customer.ulid], [key]: ulid },
                  })
                }
                onCollection={(ulid) =>
                  setCollections({ ...collections, [one.customer.ulid]: ulid })
                }
              />
            ))}
          </ul>
          <div className="flex justify-end">
            <Button
              disabled={chosen.length === 0 || !chosen.every(ready)}
              onClick={() => setOrders(chosen.map(orderOf))}
            >
              {t('review', { count: chosen.length })}
            </Button>
          </div>
        </section>
      )}

      {orders && (
        <CopiesDialog
          template={template}
          orders={orders}
          onClose={() => {
            setOrders(null);
            setPicked([]);
          }}
        />
      )}
    </div>
  );
}

interface RowProps {
  template: TemplateDetail;
  one: TemplateCustomer;
  checked: boolean;
  disabled: boolean;
  collection: string;
  chosenFor: (key: string) => string;
  onCheck: (checked: boolean) => void;
  onSource: (key: string, ulid: string) => void;
  onCollection: (ulid: string) => void;
}

const FIELD = 'h-9 w-full min-w-0 rounded-md border border-input bg-background px-2 text-sm';

function CustomerRow({
  template,
  one,
  checked,
  disabled,
  collection,
  chosenFor,
  onCheck,
  onSource,
  onCollection,
}: RowProps) {
  const { t } = useTranslation('templates');
  const { customer, copy } = one;
  // The connection of a copy stays, so there is only something to choose before it exists.
  const asks = copy
    ? []
    : template.sources.filter(
        (source) => (one.choices[source.key] ?? []).length !== 1 || !one.sources[source.key],
      );
  return (
    <li className="flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center gap-3">
        <label className="flex min-h-9 min-w-0 flex-1 basis-48 items-center gap-3">
          <Checkbox
            checked={checked && !disabled}
            disabled={disabled}
            onCheckedChange={(next) => onCheck(next === true)}
          />
          <span className="min-w-0 truncate font-medium" title={customer.name}>
            {customer.name}
          </span>
        </label>
        <Badge variant={copy?.behind ? 'default' : 'outline'}>
          {t(copy ? (copy.behind ? 'state.behind' : 'state.current') : 'state.none')}
        </Badge>
        {copy && (
          <Button asChild variant="ghost" size="sm">
            <Link to={`/dashboards/${copy.ulid}`} aria-label={t('openOf', { name: customer.name })}>
              <ExternalLink aria-hidden className="h-4 w-4" /> {t('open')}
            </Link>
          </Button>
        )}
      </div>
      {(asks.length > 0 || (!copy && one.collections.length > 1)) && (
        <div className="grid gap-3 pl-7 sm:grid-cols-2">
          {asks.map((source) => {
            const choices = one.choices[source.key] ?? [];
            return (
              <label key={source.key} className="flex min-w-0 flex-col gap-1 text-sm">
                <span>{t('source', { name: source.name })}</span>
                {choices.length === 0 ? (
                  <span className="text-xs text-muted-foreground">
                    {t('noSource', { engine: source.engine })}
                  </span>
                ) : (
                  <select
                    aria-label={t('sourceOf', { name: source.name, customer: customer.name })}
                    className={FIELD}
                    value={chosenFor(source.key)}
                    onChange={(event) => onSource(source.key, event.target.value)}
                  >
                    <option value="" disabled>
                      {t('choose')}
                    </option>
                    {choices.map((choice) => (
                      <option key={choice.ulid} value={choice.ulid}>
                        {choice.own ? choice.name : t('shared', { name: choice.name })}
                      </option>
                    ))}
                  </select>
                )}
              </label>
            );
          })}
          {!copy && one.collections.length > 1 && (
            <label className="flex min-w-0 flex-col gap-1 text-sm">
              <span>{t('collection')}</span>
              <select
                aria-label={t('collectionOf', { customer: customer.name })}
                className={FIELD}
                value={collection}
                onChange={(event) => onCollection(event.target.value)}
              >
                <option value="">{t('firstCollection')}</option>
                {one.collections.map((each) => (
                  <option key={each.ulid} value={each.ulid}>
                    {each.name}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
      )}
    </li>
  );
}
