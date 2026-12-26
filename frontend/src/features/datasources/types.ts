import type { Rhythm } from '@/features/lake/types';
import type { ReadAs } from '@/features/datasets/lib/readings';
import type { ResourcePermissions } from '@/features/access/permissions';
/**
 * Frontend mirror of the backend datasources contract:
 * - DataSource        = handlers/datasources (secrets are never present,
 *                       only hasPassword/hasSshKey booleans)
 * - ConnectionTestResult = handlers/datasources payload
 * - DataSourceSchemaPayload = ClientDbIntrospector schema JSON (+ meta from
 *                       SchemaCache: cached / introspectedAt / tablesCount)
 */

export const DATA_SOURCE_ENGINES = [
  'mysql',
  'pgsql',
  'sqlite',
  'sqlsrv',
  'clickhouse',
  'bigquery',
  'snowflake',
  'oracle',
  'firebird',
  'redshift',
  'trino',
  'athena',
  'databricks',
  'spark',
  'mongodb',
  'motherduck',
  'druid',
  'vertica',
  'sybase',
] as const;
export type Engine = (typeof DATA_SOURCE_ENGINES)[number];

export const DATA_SOURCE_MODES = ['direct', 'ssh'] as const;
export type Mode = (typeof DATA_SOURCE_MODES)[number];

/** Persisted by handlers/datasources after each test; new rows start 'unknown'. */
export type DataSourceStatus = 'online' | 'offline' | 'unknown';

/** The services of a cloud: no host:port and no SSH. */
export const WAREHOUSE_ENGINES = [
  'bigquery',
  'snowflake',
  'athena',
  'databricks',
  'motherduck',
] as const;

export function isWarehouseEngine(engine: Engine): boolean {
  return (WAREHOUSE_ENGINES as readonly string[]).includes(engine);
}

/** Of PostgreSQL, Redshift, MySQL, Oracle, MongoDB and Vertica, from the weakest to the strongest. */
export const SSL_MODES = ['disable', 'prefer', 'require', 'verify-ca', 'verify-full'] as const;
export type SslMode = (typeof SSL_MODES)[number];

export const hasSslModes = (engine: Engine) =>
  ['pgsql', 'redshift', 'mysql', 'oracle', 'mongodb', 'vertica'].includes(engine);

/** Oracle encrypts on another port, so there is nothing to prefer on this one. */
export const sslModesOf = (engine: Engine): readonly SslMode[] =>
  engine === 'oracle' ? SSL_MODES.filter((mode) => mode !== 'prefer') : SSL_MODES;

export const FIREBIRD_CHARSETS = ['UTF8', 'WIN1252', 'ISO8859_1'] as const;
export type FirebirdCharset = (typeof FIREBIRD_CHARSETS)[number];

/** Which certificates a mode has a use for. */
export const sslUses = (mode: SslMode) => ({
  authority: mode === 'verify-ca' || mode === 'verify-full',
  certificate: mode !== 'disable' && mode !== 'prefer',
});

/** The databases that each cloud lets this server enter with no password. */
export const IDENTITIES = {
  aws: ['pgsql', 'mysql'],
  google: ['pgsql', 'mysql', 'bigquery'],
  azure: ['pgsql', 'mysql', 'sqlsrv'],
} as const satisfies Record<string, Engine[]>;
export type CloudIdentity = keyof typeof IDENTITIES;

export const identitiesOf = (engine: Engine) =>
  (Object.keys(IDENTITIES) as CloudIdentity[]).filter((cloud) =>
    (IDENTITIES[cloud] as readonly Engine[]).includes(engine),
  );

/**
 * Engine-specific extras stored in the free-form `options` json:
 * - sqlsrv and sybase: `encrypt` / `trust_server_certificate` ride the DSN (see SqlSrvDsn)
 *   and default to an encrypted, certificate-validating connection.
 * - pgsql/mysql: `ssl_mode` (prefer when missing), and the certificates `ssl_ca` and
 *   `ssl_cert`. The private key of the second is in `credentials`, and never comes back.
 * - clickhouse: `secure` picks https (see ClickHouseEndpoint) and defaults off,
 *   which is why the default port hint flips 8123 → 8443 with it.
 * - bigquery: `project_id` (the project the JOB is billed to), `location` (the
 *   dataset region — BigQuery refuses to read a dataset from another one) and
 *   `max_bytes_billed`, a HARD per-query cost ceiling that overrides the
 *   instance default.
 * - snowflake: `schema`, `warehouse` and `role`. Unquoted names are folded to
 *   UPPER CASE by Snowflake itself, which the backend reproduces at the edge.
 * - oracle: `name_type` says whether the database is a service or an old SID, and `schema` whose
 *   tables to read, the ones of the user when missing.
 * - firebird: `role`, and `charset`, what its texts are in. The database is asked when missing.
 * - vertica: `schema`, and the ones of the certificates as in pgsql.
 * - druid: `secure` as in clickhouse.
 * - trino: `secure` as in clickhouse, and `schema`, where the tables without one are.
 * - athena: `location` (the region), `warehouse` (the workgroup) and `results`, the folder of S3
 *   for the answers when the workgroup has none. The access key is the username.
 * - databricks: `warehouse` (the id of the SQL warehouse) and `schema`. The username is only for
 *   the client id of a service principal.
 * - spark: `secure` is TLS, on the same port.
 * - motherduck: none. The token is the password.
 * - mongodb: `srv` when the host is a name that has the ones of its servers in the DNS, and
 *   `auth_database`, where the user is: admin when missing.
 */
export interface DataSourceOptions {
  cloud_identity?: CloudIdentity;
  ssl_mode?: SslMode;
  ssl_ca?: string;
  ssl_cert?: string;
  encrypt?: boolean;
  trust_server_certificate?: boolean;
  secure?: boolean;
  project_id?: string;
  location?: string;
  max_bytes_billed?: number;
  schema?: string;
  warehouse?: string;
  role?: string;
  results?: string;
  name_type?: 'service' | 'sid';
  charset?: FirebirdCharset;
  srv?: boolean;
  auth_database?: string;
  [key: string]: unknown;
}

interface Named {
  ulid: string;
  name: string;
}

/** Which database each customer reads in place of a connection. */
export interface CustomerDatabases {
  perCustomer: boolean;
  databases: {
    customer: Named;
    /** Null while it has none, and then its people get an error in place of data. */
    dataSource: Named | null;
    /** The connections of the customer that may answer. */
    choices: Named[];
  }[];
}

export interface CustomerDatabasesPayload {
  perCustomer: boolean;
  databases: { customerUlid: string; dataSourceUlid: string }[];
  confirmShared?: boolean;
}

export interface TableFilter {
  only: string[];
  except: string[];
}

export interface ManualRhythm {
  kind: 'manual';
}

export interface DataSource {
  permissions?: ResourcePermissions;
  ulid: string;
  name: string;
  /** The lake is a connection that nobody makes: it comes with the first table of /lake. */
  engine: Engine | 'lake';
  mode: Mode;
  host: string | null;
  port: number | null;
  database: string;
  username: string | null;
  sshHost: string | null;
  sshPort: number | null;
  sshUser: string | null;
  sshUseKey: boolean;
  readOnly: boolean;
  /**
   * Granular permissions: true = only granted members (and admins) see this
   * connector at all. A member without the grant never receives the row, so
   * this flag is only ever `true` for someone who may look at it.
   */
  restricted: boolean;
  /** Whose it is, when it is of a customer. */
  customer?: { ulid: string; name: string } | null;
  /** Each customer reads its own database in place of this one. Only administrators get it. */
  perCustomer?: boolean;
  options: DataSourceOptions | null;
  status: DataSourceStatus;
  serverVersion: string | null;
  lastCheckedAt: string | null;
  /** When the list of its tables is read again. */
  sync: Rhythm | ManualRhythm;
  syncAt: string | null;
  /** The names of the tables that people see, where * is any text. */
  tables: TableFilter;
  hasPassword: boolean;
  hasSshKey: boolean;
  /**
   * A cloud-warehouse credential is stored (BigQuery service-account JSON /
   * Snowflake RSA private key), or the private key of the SSL certificate. Like every other secret the value itself is
   * never serialized — only this boolean.
   */
  hasCredentials: boolean;
  createdAt: string | null;
  updatedAt: string | null;
}

/**
 * Create/update body (camelCase).
 * Update semantics for secrets: key absent = keep current value, explicit
 * null = clear, string = replace.
 */
export interface DataSourcePayload {
  name: string;
  engine: Engine;
  mode: Mode;
  database: string;
  readOnly: boolean;
  host?: string | null;
  port?: number | null;
  username?: string | null;
  password?: string | null;
  sshHost?: string | null;
  sshPort?: number | null;
  sshUser?: string | null;
  sshPassword?: string | null;
  sshPrivateKey?: string | null;
  sshUseKey?: boolean;
  /** BigQuery service-account JSON / Snowflake RSA private key. */
  credentials?: string | null;
  options?: DataSourceOptions | null;
  sync?: Rhythm | ManualRhythm;
  tables?: TableFilter;
  /** Null is of no customer. */
  customerUlid?: string | null;
}

export type ConnectionTestStepName = 'dns' | 'tcp' | 'connect' | 'query';

/**
 * Stable diagnosis token for a failed step. The backend classifies the driver
 * failure and sends the token; the panel translates it, so the reader gets the
 * fix in their own language and never the driver's own words.
 */
export type ConnectionTestReason =
  | 'auth_failed'
  | 'tls_failed'
  | 'tls_unsupported'
  | 'certificate_untrusted'
  | 'certificate_host'
  | 'host_unresolved'
  | 'connection_refused'
  | 'timed_out'
  | 'unknown_database'
  | 'permission_denied';

export interface ConnectionTestStep {
  step: ConnectionTestStepName;
  ok: boolean;
  ms: number;
  message?: string;
  reason?: ConnectionTestReason;
  /** Error code of the classified failure (`datasource.unreachable`, …). */
  code?: string;
  /**
   * Raw driver text. Present only for an owner/admin while the server's
   * `expose_driver_errors` switch is on — treat it as optional forever.
   */
  driverMessage?: string;
}

export interface ConnectionTestResult {
  ok: boolean;
  version: string | null;
  latencyMs: number | null;
  steps: ConnectionTestStep[];
}

export interface SchemaColumn {
  name: string;
  type: string;
  isPrimary: boolean;
  isForeign: boolean;
  allowNull: boolean;
  /** What the values are, when the type does not tell: a date in a text, with how it is written. */
  readAs?: ReadAs;
  references: { table: string; column: string } | null;
}

export interface SchemaIndex {
  name: string;
  columns: string[];
  unique: boolean;
}

export interface SchemaTable {
  name: string;
  type: 'table' | 'view';
  rowCount: number | null;
  columns: SchemaColumn[];
  indexes: SchemaIndex[];
}

export interface DataSourceSchemaPayload {
  engine: string;
  tables: SchemaTable[];
}

export interface SchemaMeta {
  cached: boolean;
  /** Current spelling. `introspectedAt` is the legacy alias for the same value. */
  syncedAt: string | null;
  introspectedAt: string | null;
  tablesCount: number;
}

/** Schema envelope kept together so the UI can render the meta line. */
export interface SchemaResult {
  schema: DataSourceSchemaPayload;
  meta: SchemaMeta;
}

/** What would stop working if everything read another connection. */
export interface ReplacementPlan {
  models: number;
  cards: number;
  /** Published ones, which change for who reads them. */
  dashboards: number;
  problems: {
    /** A table has no ulid. */
    kind: 'dataset' | 'widget' | 'table';
    ulid: string;
    name: string;
    reason: 'missing_tables' | 'missing_columns' | 'other_sql' | 'unreadable' | 'shows_hidden';
    missing: string[];
  }[];
  warnings: ('opens_content' | 'closes_content' | 'leaves_names')[];
  /** The tables that the rules about rows open to other people there. Only `closed` may go on. */
  access: { table: string; change: 'closed' | 'more_rows' | 'more_columns'; columns: string[] }[];
  review: string;
}
