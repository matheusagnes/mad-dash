import { Loader2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  problem,
  useConnections,
  useServices,
  wrongFields,
  type Connection,
  type Service,
} from '@/features/connectors/api';
import { ConnectStep } from '@/features/connectors/ConnectStep';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useAlertMetrics } from '../queries';
import { useSaveOutlet, type Outlet } from '../outlets';
import { scheduleOf, subscriptionSchedule } from '../schedule';
import { SCHEDULE_KINDS } from '../types';
import { ScheduleFields } from './ScheduleFields';

const smallSelect =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

/** A name that BigQuery takes, made of what the card is called. */
export const tableFrom = (name: string) =>
  name
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/[^\p{L}\p{N}]+/gu, '_')
    .replace(/[^A-Za-z0-9_]/g, '')
    .replace(/^_+|_+$/g, '')
    .toLowerCase()
    .slice(0, 200);

interface Props {
  widgetUlid: string;
  widgetName: string;
  /** The one to change, or null for a new one. */
  outlet: Outlet | null;
  /** Where the page of a service brings the person back to. */
  back: string;
  onDone: () => void;
}

/** Where the rows of a card go, with which account and when. */
export function OutletForm(props: Props) {
  const { t } = useTranslation('notifications');
  const services = useServices();
  const connections = useConnections(true);
  if (services.isError || connections.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {t('errors.loadFailed')}
      </p>
    );
  }
  if (!services.data || !connections.data) return <Skeleton className="h-40" />;
  return (
    <Ready
      {...props}
      services={services.data.filter((one) => one.takes)}
      connections={connections.data}
    />
  );
}

function Ready({
  widgetUlid,
  widgetName,
  outlet,
  back,
  onDone,
  services,
  connections,
}: Props & { services: Service[]; connections: Connection[] }) {
  const { t } = useTranslation('notifications');
  const id = useId();
  // Whether each customer has a database is told with the metrics of the card.
  const card = useAlertMetrics(widgetUlid, true);
  const save = useSaveOutlet(widgetUlid);
  // The one that was just made comes first, for who came back from the page of a service.
  const usable = connections
    .filter((one) => services.some((service) => service.name === one.connector))
    .sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  const [serviceName, setServiceName] = useState(
    outlet?.connector ?? usable[0]?.connector ?? services[0]?.name ?? '',
  );
  const [chosen, setChosen] = useState(outlet?.connection?.ulid ?? '');
  const [connecting, setConnecting] = useState(false);
  const [name, setName] = useState(outlet?.name ?? widgetName.slice(0, 120));
  const [table, setTable] = useState(outlet?.table ?? tableFrom(widgetName));
  const [startOver, setStartOver] = useState(false);
  const [customer, setCustomer] = useState(outlet?.customer?.ulid ?? '');
  const perCustomer = card.data?.perCustomer === true || customer !== '';
  const [schedule, setSchedule] = useState(() => scheduleOf(outlet));

  const service = services.find((one) => one.name === serviceName);
  const mine = usable.filter((one) => one.connector === serviceName);
  const connection = mine.find((one) => one.ulid === chosen) ?? mine[0];
  const hasTable = service?.options.some((option) => option.name === 'table') === true;
  const wrong = wrongFields(save.error);

  const submit = () => {
    if (!connection) return;
    save.mutate(
      {
        ulid: outlet?.ulid ?? null,
        connection: connection.ulid,
        name: name.trim(),
        ...(hasTable ? { table: table.trim() } : {}),
        ...(startOver ? { startOver } : {}),
        ...subscriptionSchedule(schedule),
        enabled: outlet?.enabled ?? true,
        ...(perCustomer ? { customerUlid: customer || null } : {}),
      },
      {
        onSuccess: () => {
          toast.success(t('outlets.saved'));
          onDone();
        },
      },
    );
  };

  return (
    <div className="space-y-4 rounded-md border p-3">
      <fieldset>
        <legend className="mb-2 text-xs font-medium">{t('outlets.service')}</legend>
        <div className="grid gap-2 sm:grid-cols-2">
          {services.map((one) => (
            <label
              key={one.name}
              className="flex min-h-11 cursor-pointer items-start gap-2 rounded-md border p-3 text-sm has-[:checked]:border-primary has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring"
            >
              <input
                type="radio"
                name={`${id}-service`}
                className="mt-1 accent-primary"
                checked={one.name === serviceName}
                onChange={() => {
                  setServiceName(one.name);
                  setConnecting(false);
                }}
              />
              <span>
                <span className="block font-medium">{one.title}</span>
                <span className="block text-xs text-muted-foreground">
                  {t(`connectors:services.${one.name}`, { defaultValue: '' })}
                </span>
              </span>
            </label>
          ))}
        </div>
      </fieldset>

      {service && (connecting || !connection) ? (
        <>
          <ConnectStep
            key={service.name}
            service={service}
            back={back}
            onConnected={(made) => {
              setChosen(made.ulid);
              setConnecting(false);
            }}
          />
          <div className="flex justify-end">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => (connection ? setConnecting(false) : onDone())}
            >
              {t('common:cancel')}
            </Button>
          </div>
        </>
      ) : (
        <form
          className="space-y-4"
          onSubmit={(event) => {
            event.preventDefault();
            submit();
          }}
        >
          <div className="grid items-end gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
            <div className="space-y-1">
              <Label htmlFor={`${id}-connection`} className="text-xs">
                {t('outlets.connection')}
              </Label>
              <select
                id={`${id}-connection`}
                className={`${smallSelect} w-full`}
                value={connection?.ulid ?? ''}
                onChange={(event) => setChosen(event.target.value)}
              >
                {mine.map((one) => (
                  <option key={one.ulid} value={one.ulid}>
                    {one.identity && one.identity !== one.name
                      ? `${one.name} (${one.identity})`
                      : one.name}
                  </option>
                ))}
              </select>
            </div>
            <Button type="button" variant="outline" size="sm" onClick={() => setConnecting(true)}>
              {t('connectors:connectAnother')}
            </Button>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor={`${id}-name`} className="text-xs">
                {t(hasTable ? 'outlets.name' : 'outlets.spreadsheetName')}
              </Label>
              <Input
                id={`${id}-name`}
                className="h-8 text-xs"
                required
                maxLength={120}
                aria-invalid={wrong.includes('name') || undefined}
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            </div>
            {hasTable && (
              <div className="space-y-1">
                <Label htmlFor={`${id}-table`} className="text-xs">
                  {t('outlets.table')}
                </Label>
                <Input
                  id={`${id}-table`}
                  className="h-8 font-mono text-xs"
                  required
                  maxLength={200}
                  pattern="[A-Za-z0-9_]+"
                  aria-invalid={wrong.includes('table') || undefined}
                  aria-describedby={`${id}-table-hint`}
                  value={table}
                  onChange={(event) => setTable(event.target.value)}
                />
                <p id={`${id}-table-hint`} className="text-xs text-muted-foreground">
                  {t('outlets.tableHint')}
                </p>
              </div>
            )}
          </div>

          {outlet?.url != null && !hasTable && (
            <label className="flex items-start gap-2 text-xs">
              <Checkbox
                className="mt-0.5"
                checked={startOver}
                onCheckedChange={(checked) => setStartOver(checked === true)}
              />
              <span>{t('outlets.startOver')}</span>
            </label>
          )}

          {perCustomer && (
            <ReaderChoice
              id={`${id}-customer`}
              value={customer}
              none={t('customers:reader.base')}
              hint={t('customers:reader.baseHint')}
              onChange={setCustomer}
            />
          )}

          <ScheduleFields
            idPrefix={id}
            kinds={SCHEDULE_KINDS}
            value={schedule}
            onChange={(change) => setSchedule((now) => ({ ...now, ...change }))}
          />

          <p className="text-xs text-muted-foreground">
            {t(hasTable ? 'outlets.whoSeesTable' : 'outlets.whoSeesSpreadsheet')}
          </p>

          {save.isError && (
            <p role="alert" className="text-xs font-medium text-destructive">
              {problem(save.error, t)}
            </p>
          )}

          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" size="sm" onClick={onDone}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" size="sm" disabled={save.isPending}>
              {save.isPending && <Loader2 aria-hidden className="h-3.5 w-3.5 animate-spin" />}
              {t('common:save')}
            </Button>
          </div>
        </form>
      )}
    </div>
  );
}
