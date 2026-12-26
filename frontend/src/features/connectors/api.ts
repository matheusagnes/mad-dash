import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { api, ApiError } from '@/lib/http';

export interface Field {
  name: string;
  secret: boolean;
  address: boolean;
  required: boolean;
  choices: string[];
  default: string;
  /** It has many lines, as a file does. */
  long: boolean;
}

/** Where one of the lists of a service is, to begin from. */
export interface Sample {
  name: string;
  title: string;
  options: Partial<TableOptions>;
}

/** A service that can be connected. */
export interface Service {
  name: string;
  title: string;
  category: string;
  docs: string;
  ends: string | null;
  /** What has to be registered at the service first, or null for one with a key. */
  app: string | null;
  ready: boolean;
  /** Whether there is a dashboard to make for its accounts. */
  board: boolean;
  fields: Field[];
  options: Field[];
  /** The person says what its tables are. */
  explores: boolean;
  samples: Sample[];
  /** It takes the rows of a card, and gives none. */
  takes: boolean;
  /** Its only permission also lets somebody change things there. */
  writesToo: boolean;
  rhythms: number[];
}

export interface AppState {
  app: string;
  from: 'organization' | 'installation' | '';
  clientId: string;
  fields: string[];
  callback: string;
  /** The apps of the service have no secret. */
  public: boolean;
  connections: number;
}

export type ConnectionStatus = 'active' | 'expiring' | 'reconnect';

export interface Connection {
  ulid: string;
  connector: string;
  name: string;
  identity: string | null;
  fields: Record<string, string>;
  status: ConnectionStatus;
  error: string | null;
  errorReason: string | null;
  endsAt: string | null;
  accounts: number;
  createdAt: string;
}

export interface Run {
  ulid: string;
  table: string;
  kind: 'scheduled' | 'asked' | 'again';
  status: 'waiting' | 'reading' | 'done' | 'failed' | 'cancelled';
  rows: number;
  parts: number;
  from: string | null;
  until: string | null;
  at: string | null;
  error: string | null;
  errorReason: string | null;
  readyAt: string;
  startedAt: string | null;
  finishedAt: string | null;
  /** Why the rows may not add up to what the service shows. */
  notes: ('grouped' | 'hidden' | 'sampled' | 'same')[];
}

export interface AccountTable {
  stream: string;
  name: string;
  mode: 'whole' | 'window' | 'changed' | 'daily' | '';
  enabled: boolean;
  personal: string[];
  personalColumns: string[];
  rows: number | null;
  since: string | null;
  syncedAt: string | null;
  missing: string[];
  fresh: string[];
  lastRun: Run | null;
}

/** What somebody chose of a source whose tables a person decides. */
export interface TableOptions {
  [name: string]: unknown;
  table: string;
  columns: Column[];
  key?: string[];
}

export interface Account {
  ulid: string;
  connector: string;
  name: string;
  reference: string;
  currency: string | null;
  timezone: string | null;
  options: Partial<TableOptions> | null;
  everyHours: number;
  enabled: boolean;
  nextAt: string | null;
  dataSource: { ulid: string; name: string };
  /** Whose the data source is. */
  customer: { ulid: string; name: string } | null;
  /** Whether there is a dashboard to make for the service, and the one that was made. */
  ready: boolean;
  dashboard: { ulid: string; name: string } | null;
  connection: { ulid: string | null; name: string; status: ConnectionStatus };
  /** The names of its tables and columns, by the ones that they are stored with. */
  titles: Record<string, string>;
  tables: AccountTable[];
  canEdit: boolean;
  /** Whether the person may choose what is read, which needs the connection too. */
  canChange: boolean;
  personalChoice: boolean;
}

export const COLUMN_TYPES = ['text', 'integer', 'number', 'date', 'moment', 'boolean'] as const;

export interface Column {
  name: string;
  type: (typeof COLUMN_TYPES)[number];
  from: string;
  label: string;
  money: boolean;
  percent: boolean;
  comma: boolean;
  personal: boolean;
}

export interface Preview {
  places: string[];
  columns: Column[];
  rows: string[][];
  key: string[];
}

export interface Available {
  id: string;
  name: string;
  currency: string;
  timezone: string;
}

const base = '/api/v1/connectors';
const key = ['connectors'] as const;

/** A run that did not end is looked at again after this. */
const SOON = 4000;

export const isOpen = (run: Run | null) => run?.status === 'waiting' || run?.status === 'reading';

export const useServices = () =>
  useQuery({ queryKey: [...key, 'services'], queryFn: () => api.get<Service[]>(base) });

export const useApps = (enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'apps'],
    queryFn: () => api.get<AppState[]>(`${base}/apps`),
    enabled,
  });

export const useConnections = (enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'connections'],
    queryFn: () => api.get<Connection[]>(`${base}/connections`),
    enabled,
  });

export const useAccounts = () =>
  useQuery({
    queryKey: [...key, 'accounts'],
    queryFn: () => api.get<Account[]>(`${base}/accounts`),
    refetchInterval: (query) =>
      query.state.data?.some((account) => account.tables.some((table) => isOpen(table.lastRun)))
        ? SOON
        : false,
  });

export const useRuns = (account: string) =>
  useQuery({
    queryKey: [...key, 'runs', account],
    queryFn: () => api.get<Run[]>(`${base}/accounts/${account}/runs`),
    staleTime: 0,
  });

export interface HealthFinding {
  code: string;
  severity: 'high' | 'medium' | 'low';
  points: number;
  title: string;
  advice: string;
  /** Null for something about the whole account. */
  campaign: { id: string; name: string } | null;
  evidence: { name: string; label: string; value: number; unit: string; text: string }[];
  since: string;
  until: string;
  /** What mends it, when it can be done from here. */
  fix: '' | 'pause' | 'resume' | 'creative';
}

export interface HealthCheck {
  code: string;
  title: string;
  looks: string;
  result: 'found' | 'passed' | 'not_given' | 'few_data';
}

/** The words come from the server, in the language of the person. */
export interface Health {
  /** Null when there is too little to judge. */
  score: number | null;
  grade: 'good' | 'fair' | 'poor' | null;
  since: string;
  until: string;
  currency: string | null;
  /** The same ad account, when people may change its ads from here. */
  adAccountUlid: string | null;
  findings: HealthFinding[];
  checks: HealthCheck[];
}

/** Only an ad account has it. */
export const hasHealth = (account: Account) =>
  account.tables.some((table) => table.stream === 'health');

export const useHealth = (account: string) =>
  useQuery({
    queryKey: [...key, 'health', account],
    queryFn: () => api.get<Health>(`${base}/accounts/${account}/health`),
  });

/** What the connection opens is asked to the service, so it is not asked again by itself. */
export const useAvailable = (connection: string, enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'available', connection],
    queryFn: () => api.get<Available[]>(`${base}/connections/${connection}/accounts`),
    enabled,
    retry: false,
    refetchOnWindowFocus: false,
  });

/** Every change is about something that this screen shows. */
function useChange<Sent, Got>(change: (sent: Sent) => Promise<Got>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => {
      void client.invalidateQueries({ queryKey: key });
      void client.invalidateQueries({ queryKey: ['datasources'] });
    },
  });
}

export const useSaveApp = () =>
  useChange(
    ({
      app,
      ...body
    }: {
      app: string;
      clientId: string;
      clientSecret: string;
      fields: Record<string, string>;
    }) => api.put<AppState>(`${base}/apps/${app}`, body),
  );

export const useForgetApp = () =>
  useChange((app: string) => api.delete<null>(`${base}/apps/${app}`));

export interface Typed {
  connector: string;
  name?: string;
  fields: Record<string, string>;
}

export const useConnect = () =>
  useChange((body: Typed) => api.post<Connection>(`${base}/connections`, body));

/** The answer is the address where the person signs in. */
export const useStartLogin = () =>
  useChange((body: Typed & { connection?: string }) =>
    api.post<{ url: string }>(`${base}/logins`, body),
  );

export const finishLogin = (body: { state: string; code: string }) =>
  api.post<Connection>(`${base}/logins/finish`, body);

export const useEditConnection = () =>
  useChange(({ ulid, ...body }: { ulid: string; name?: string; fields?: Record<string, string> }) =>
    api.patch<Connection>(`${base}/connections/${ulid}`, body),
  );

export const useCheckConnection = () =>
  useChange((ulid: string) => api.post<Connection>(`${base}/connections/${ulid}/check`));

export const useDisconnect = () =>
  useChange((ulid: string) => api.delete<null>(`${base}/connections/${ulid}`));

/** It changes nothing, so nothing is read again after it. */
export const useExplore = () =>
  useMutation({
    mutationFn: ({
      connection,
      options,
    }: {
      connection: string;
      options: Record<string, unknown>;
    }) => api.post<Preview>(`${base}/connections/${connection}/explore`, { options }),
  });

export const useMakeDashboard = () =>
  useChange((account: string) =>
    api.post<{ ulid: string; name: string }>(`${base}/accounts/${account}/dashboard`),
  );

export interface Adding {
  connection: string;
  dataSourceUlid?: string;
  dataSourceName?: string;
  restricted?: boolean;
  customerUlid?: string;
  hours: number;
  accounts: { reference?: string; name?: string; options?: Record<string, unknown> }[];
}

export const useAddAccounts = () =>
  useChange((body: Adding) => api.post<Account[]>(`${base}/accounts`, body));

export interface AccountChange {
  name?: string;
  hours?: number;
  enabled?: boolean;
  options?: Record<string, unknown>;
  tables?: Record<string, boolean>;
  personal?: Record<string, string[]>;
}

export const useEditAccount = () =>
  useChange(({ ulid, ...body }: AccountChange & { ulid: string }) =>
    api.patch<Account>(`${base}/accounts/${ulid}`, body),
  );

export const useRemoveAccount = () =>
  useChange((ulid: string) => api.delete<null>(`${base}/accounts/${ulid}`));

export const useReadNow = () =>
  useChange((ulid: string) => api.post<Account>(`${base}/accounts/${ulid}/sync`));

export const useStopReading = () =>
  useChange((ulid: string) => api.post<Account>(`${base}/accounts/${ulid}/cancel`));

export const useReadAgain = () =>
  useChange(({ ulid, ...body }: { ulid: string; from: string; to: string }) =>
    api.post<Account>(`${base}/accounts/${ulid}/redo`, body),
  );

/** The reasons that say more than the code they come with. */
const REASONS: Record<string, string> = {
  insecure: 'connector.insecure',
  private: 'connector.private',
  connection: 'connector.not_yours',
  page: 'connector.page',
  scope: 'connector.scope',
  host_key: 'connector.host_key',
  private_key: 'connector.private_key',
  certificate: 'connector.certificate',
  empty: 'connector.empty',
  outlets: 'connector.sending',
};

export function explain(code: string, reason: unknown, t: TFunction): string {
  const known = typeof reason === 'string' ? REASONS[reason] : undefined;
  return t(`errors:${known ?? code}`, {
    defaultValue: t('errors:http.unexpected'),
    column: typeof reason === 'string' ? reason.replaceAll('_', ' ') : '',
  });
}

export function problem(error: unknown, t: TFunction): string {
  if (!(error instanceof ApiError)) return t('errors:http.unexpected');
  // Only a reading tries again by itself.
  const code = error.code === 'connector.unavailable' ? 'connector.no_answer' : error.code;
  return explain(code, error.details?.outlets ? 'outlets' : error.details?.reason, t);
}

/** The fields that were refused, by their names. */
export function wrongFields(error: unknown): string[] {
  if (!(error instanceof ApiError) || error.code !== 'validation.failed') return [];
  return Object.keys(error.details ?? {}).map((name) => name.replace(/^fields\./, ''));
}
