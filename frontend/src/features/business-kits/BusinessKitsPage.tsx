import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowRight, Check, Loader2, PackageOpen } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import type { TableAddress } from '@/features/browse/api';
import { useBrowseTables } from '@/features/browse/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { businessKitsApi, KIT_IDS, type KitId, type KitPayload } from './api';

const selectClass =
  'h-10 w-full min-w-0 rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** Their value is a time, and not money. */
const TIMED: readonly KitId[] = ['operations', 'tickets'];
/** Their summary is by month. */
const MONTHLY: readonly KitId[] = ['invoicing', 'cash', 'people'];

export function BusinessKitsPage() {
  const { t } = useTranslation('kits');
  const { role, isPending } = useCurrentRole();
  if (isPending) return <p role="status">{t('loading')}</p>;
  if (role === null || role === 'viewer') return <p role="alert">{t('forbidden')}</p>;
  return <KitBuilder />;
}

function KitBuilder() {
  const { t, i18n } = useTranslation('kits');
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [params] = useSearchParams();
  const [kit, setKit] = useState<KitId>('sales');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [address, setAddress] = useState<TableAddress | null>(() => {
    const datasource = params.get('datasource');
    const table = params.get('table');
    return datasource && table ? { datasource, table } : null;
  });
  const [mapping, setMapping] = useState({ date: '', value: '', group: '', status: '' });
  const [statusValue, setStatusValue] = useState('');
  const [currency, setCurrency] = useState('');
  const [name, setName] = useState('');
  const [readerSource, setReaderSource] = useState('');
  const tables = useBrowseTables({ q: search, page });
  const fields = useQuery({
    queryKey: ['business-kits', 'fields', address],
    queryFn: () => businessKitsApi.fields(address!),
    enabled: address !== null,
  });
  const preview = useMutation({ mutationFn: businessKitsApi.preview });
  const onSuccess = (dashboard: { ulid: string }) => {
    for (const key of [
      'dashboards',
      'widgets',
      'datasets',
      'datasources',
      'browse',
      'onboarding',
    ]) {
      void queryClient.invalidateQueries({ queryKey: [key] });
    }
    void navigate(`/dashboards/${dashboard.ulid}/edit`);
  };
  const create = useMutation({ mutationFn: businessKitsApi.create, onSuccess });
  const example = useMutation({ mutationFn: businessKitsApi.example, onSuccess });
  const labels = t(`${kit}.labels`, { returnObjects: true }) as Record<string, string>;
  const locale = i18n.resolvedLanguage ?? 'en';
  const hasMoney = !TIMED.includes(kit);
  const description = [
    t(`${kit}.definition`),
    t(MONTHLY.includes(kit) ? 'limitsMonthly' : 'limits'),
    t('sourceSummary', { table: address?.table ?? '' }),
    ...(['date', 'value', 'group'] as const)
      .filter((slot) => mapping[slot])
      .map((slot) => `${t(`${kit}.${slot}`)}: ${mapping[slot]}`),
    mapping.status
      ? t('filterSummary', { column: mapping.status, value: statusValue })
      : t('allStatuses'),
    hasMoney ? t('currencySummary', { currency: currency || t('noCurrency') }) : '',
  ]
    .filter(Boolean)
    .join('\n');
  const payload: KitPayload = {
    ...(address ?? { datasource: '', table: '' }),
    kit,
    name: name.trim() || t(`${kit}.title`),
    description,
    labels,
    locale,
    readerSource: readerSource.trim(),
    mapping: {
      date: mapping.date,
      value: mapping.value,
      ...(mapping.group ? { group: mapping.group } : {}),
      ...(mapping.status ? { status: mapping.status } : {}),
    },
    ...(mapping.status ? { statusValue } : {}),
    ...(currency && hasMoney ? { currency } : {}),
  };
  const reviewed =
    preview.isSuccess && JSON.stringify(preview.variables) === JSON.stringify(payload);
  const ready =
    fields.isSuccess &&
    !!mapping.date &&
    !!mapping.value &&
    (!mapping.status || !!statusValue.trim());
  const busy = preview.isPending || create.isPending || example.isPending;
  const selectedKey = address ? JSON.stringify(address) : '';
  const choices = (tables.data?.tables ?? []).flatMap((table) =>
    table.dataSource.ulid
      ? [
          {
            key: JSON.stringify({ datasource: table.dataSource.ulid, table: table.name }),
            label: `${table.displayName || table.name} · ${table.dataSource.name}`,
          },
        ]
      : [],
  );

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-6">
      <header>
        <h1 className="text-2xl font-bold tracking-tight">{t('title')}</h1>
        <p className="mt-2 text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>
      <fieldset disabled={busy} className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <legend className="mb-3 font-semibold">{t('chooseKit')}</legend>
        {KIT_IDS.map((id) => (
          <label
            key={id}
            className={`flex cursor-pointer flex-col gap-2 rounded-xl border p-5 ${kit === id ? 'border-primary bg-primary/5' : 'border-border bg-card'}`}
          >
            <span className="flex items-center gap-2 font-semibold">
              <input
                type="radio"
                name="business-kit"
                value={id}
                checked={kit === id}
                onChange={() => {
                  setKit(id);
                  setName('');
                  example.reset();
                }}
              />
              {t(`${id}.title`)}
            </span>
            <span className="text-sm text-muted-foreground">{t(`${id}.summary`)}</span>
          </label>
        ))}
      </fieldset>
      <div className="flex flex-wrap items-center gap-3">
        <Button
          variant="outline"
          className="max-sm:min-h-11"
          disabled={busy}
          aria-describedby="kit-example-hint"
          onClick={() =>
            example.mutate({
              kit,
              name: t('exampleName', { kit: t(`${kit}.title`) }),
              description: t(`${kit}.definition`),
              labels,
              locale,
              readerSource: t('exampleSource'),
            })
          }
        >
          {example.isPending && (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin motion-reduce:animate-none" />
          )}
          {t('example')}
        </Button>
        <p id="kit-example-hint" className="min-w-0 flex-1 text-sm text-muted-foreground">
          {t('exampleHint')}
        </p>
        {example.isError && (
          <p role="alert" className="w-full text-sm text-destructive">
            {errorText(example.error, t('createError'))}
          </p>
        )}
      </div>
      <section className="rounded-xl border border-border bg-card p-5">
        <h2 className="font-semibold">{t('chooseData')}</h2>
        <p className="my-2 text-sm text-muted-foreground">{t(`${kit}.grain`)}</p>
        <fieldset disabled={busy} className="grid gap-3 sm:grid-cols-2">
          <div className="min-w-0 space-y-2">
            <Label htmlFor="kit-search">{t('search')}</Label>
            <Input
              id="kit-search"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
            />
          </div>
          <div className="min-w-0 space-y-2">
            <Label htmlFor="kit-table">{t('table')}</Label>
            <select
              id="kit-table"
              className={selectClass}
              value={selectedKey}
              onChange={(e) => {
                setAddress(e.target.value ? (JSON.parse(e.target.value) as TableAddress) : null);
                setMapping({ date: '', value: '', group: '', status: '' });
                setStatusValue('');
              }}
            >
              <option value="">{t('selectTable')}</option>
              {selectedKey && !choices.some((item) => item.key === selectedKey) && (
                <option value={selectedKey}>{address?.table}</option>
              )}
              {choices.map((item) => (
                <option key={item.key} value={item.key}>
                  {item.label}
                </option>
              ))}
            </select>
          </div>
        </fieldset>
        {tables.isPending && (
          <p role="status" className="mt-3 text-sm">
            {t('loading')}
          </p>
        )}
        {tables.isError && (
          <Button variant="outline" onClick={() => void tables.refetch()}>
            {t('retry')}
          </Button>
        )}
        {tables.isSuccess && !choices.length && (
          <p className="mt-3 text-sm text-muted-foreground">{t('noTables')}</p>
        )}
        <div className="mt-3 flex flex-wrap items-center gap-2">
          {((tables.data?.meta.total ?? 0) > (tables.data?.meta.perPage ?? 30) || page > 1) && (
            <>
              <Button
                variant="outline"
                disabled={page <= 1 || tables.isFetching || busy}
                onClick={() => setPage(page - 1)}
              >
                {t('previous')}
              </Button>
              <span className="text-sm">{t('page', { page })}</span>
              <Button
                variant="outline"
                disabled={
                  page * (tables.data?.meta.perPage ?? 30) >= (tables.data?.meta.total ?? 0) ||
                  tables.isFetching ||
                  busy
                }
                onClick={() => setPage(page + 1)}
              >
                {t('next')}
              </Button>
            </>
          )}
          <Button variant="link" asChild>
            <Link to="/getting-started">{t('connect')}</Link>
          </Button>
        </div>
      </section>
      {address && (
        <section className="rounded-xl border border-border bg-card p-5">
          <h2 className="font-semibold">{t('mapFields')}</h2>
          <p className="my-2 text-sm text-muted-foreground">{t('mappingHelp')}</p>
          {fields.isPending && <p role="status">{t('loading')}</p>}
          {fields.isError && (
            <div role="alert">
              <p>{t('schemaError')}</p>
              <Button variant="outline" onClick={() => void fields.refetch()}>
                {t('retry')}
              </Button>
            </div>
          )}
          {fields.isSuccess && (
            <fieldset disabled={busy} className="grid gap-4 sm:grid-cols-2">
              {(['date', 'value', 'group', 'status'] as const).map((slot) => {
                const options = fields.data.filter((field) =>
                  slot === 'date'
                    ? ['date', 'datetime'].includes(field.type)
                    : slot === 'value'
                      ? field.type === 'number'
                      : slot === 'status'
                        ? field.type === 'string'
                        : ['string', 'number', 'boolean'].includes(field.type),
                );
                return (
                  <div key={slot} className="min-w-0 space-y-2">
                    <Label htmlFor={`kit-${slot}`}>
                      {slot === 'status' ? t('status') : t(`${kit}.${slot}`)}
                    </Label>
                    <select
                      id={`kit-${slot}`}
                      className={selectClass}
                      value={mapping[slot]}
                      onChange={(e) => setMapping({ ...mapping, [slot]: e.target.value })}
                    >
                      <option value="">
                        {t(slot === 'group' || slot === 'status' ? 'optional' : 'required')}
                      </option>
                      {options.map((field) => (
                        <option key={field.name} value={field.name}>
                          {field.label} · {field.name}
                        </option>
                      ))}
                    </select>
                    {options.length === 0 && (slot === 'date' || slot === 'value') && (
                      <p className="text-sm text-destructive">{t('noCompatible')}</p>
                    )}
                  </div>
                );
              })}
              {mapping.status && (
                <div className="space-y-2">
                  <Label htmlFor="kit-status-value">{t('statusValue')}</Label>
                  <Input
                    id="kit-status-value"
                    maxLength={200}
                    value={statusValue}
                    onChange={(e) => setStatusValue(e.target.value)}
                  />
                  <p className="text-xs text-muted-foreground">{t('statusHelp')}</p>
                </div>
              )}
              {hasMoney && (
                <div className="space-y-2">
                  <Label htmlFor="kit-currency">{t('currency')}</Label>
                  <select
                    id="kit-currency"
                    className={selectClass}
                    value={currency}
                    onChange={(e) => setCurrency(e.target.value)}
                  >
                    <option value="">{t('noCurrency')}</option>
                    {['BRL', 'USD', 'EUR'].map((code) => (
                      <option key={code}>{code}</option>
                    ))}
                  </select>
                </div>
              )}
              <div className="space-y-2">
                <Label htmlFor="kit-reader-source">{t('readerSource')}</Label>
                <Input
                  id="kit-reader-source"
                  maxLength={300}
                  value={readerSource}
                  onChange={(event) => setReaderSource(event.target.value)}
                  placeholder={t('readerSourceExample')}
                  aria-describedby="kit-reader-source-hint"
                />
                <p id="kit-reader-source-hint" className="text-xs text-foreground">
                  {t('readerNotesHint')}
                </p>
              </div>
              <div className="space-y-2">
                <Label htmlFor="kit-name">{t('name')}</Label>
                <Input
                  id="kit-name"
                  maxLength={120}
                  placeholder={t(`${kit}.title`)}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </div>
            </fieldset>
          )}
        </section>
      )}
      <section className="rounded-xl border border-border bg-card p-5">
        <h2 className="flex items-center gap-2 font-semibold">
          <PackageOpen aria-hidden className="h-5 w-5 text-primary" />
          {t('review')}
        </h2>
        <p className="my-3 whitespace-pre-line text-sm leading-relaxed text-muted-foreground">
          {description}
        </p>
        {reviewed && (
          <div role="status" className="mb-4 rounded-lg bg-muted p-4">
            <p className="mb-2 flex items-center gap-2 font-medium">
              <Check aria-hidden className="h-4 w-4" />
              {t('ready')}
            </p>
            <ul className="list-inside list-disc text-sm">
              {preview.data.cards.map((card) => (
                <li key={card.name} className="mb-3">
                  <strong>{card.name}</strong>
                  {card.readerNotes?.definition && (
                    <p className="mt-1 whitespace-pre-line leading-relaxed">
                      {card.readerNotes.definition}
                    </p>
                  )}
                  <p className="mt-1">
                    {t('readerSource')}: {card.readerNotes?.source || t('readerSourceMissing')}
                  </p>
                </li>
              ))}
            </ul>
          </div>
        )}
        {(preview.isError || create.isError) && (
          <p role="alert" className="mb-3 text-sm text-destructive">
            {t('createError')}
          </p>
        )}
        <Button
          disabled={!ready || busy}
          onClick={() => (reviewed ? create.mutate(payload) : preview.mutate(payload))}
        >
          {busy ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <ArrowRight aria-hidden className="h-4 w-4" />
          )}
          {create.isPending
            ? t('creating')
            : preview.isPending
              ? t('checking')
              : reviewed
                ? t('create')
                : t('check')}
        </Button>
      </section>
    </div>
  );
}
