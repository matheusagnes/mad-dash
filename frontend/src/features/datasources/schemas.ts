/**
 * Connection form model: zod schema (built with a translator so messages are
 * localized), defaults, and the values → API payload mapping.
 *
 * Conditional rules:
 * - sqlite: only name + database (file path) matter — no host/credentials.
 * - mysql/pgsql/sqlsrv/clickhouse: host + username required; port optional
 *   (defaults 3306/5432/1433/8123).
 * - sqlsrv and sybase only: two TLS switches ride the `options` json (encrypt defaults on,
 *   trust-certificate defaults off).
 * - clickhouse only: one `secure` switch rides the `options` json (defaults
 *   off). It picks https, so the default PORT moves with it — 8123 → 8443.
 * - bigquery/snowflake (the cloud warehouses): NO host:port, NO SSH, and a
 *   credential FILE instead of a password — the service-account JSON / the RSA
 *   private key. Their engine fields ride the `options` json (project+location
 *   +cost cap / schema+warehouse+role).
 * - mode 'ssh' (non-sqlite, non-warehouse only): sshHost + sshUser required.
 *
 * Secret semantics on edit: a BLANK password/key field means "keep the stored
 * secret" — the key is omitted from the payload entirely (the backend only
 * touches secrets present in the request body).
 */
import type { TFunction } from 'i18next';
import type { Rhythm } from '@/features/lake/types';
import { z } from 'zod';
import {
  DATA_SOURCE_ENGINES,
  DATA_SOURCE_MODES,
  FIREBIRD_CHARSETS,
  hasSslModes,
  isWarehouseEngine,
  SSL_MODES,
  sslUses,
  type CloudIdentity,
  type DataSource,
  type DataSourcePayload,
  type Engine,
  type FirebirdCharset,
  type SslMode,
} from './types';

export interface ConnectionFormValues {
  name: string;
  engine: Engine;
  mode: (typeof DATA_SOURCE_MODES)[number];
  host: string;
  /** Kept as string for the controlled input; '' = use the engine default. */
  port: string;
  database: string;
  username: string;
  /** '' on edit = keep the stored password. */
  password: string;
  sshHost: string;
  sshPort: string;
  sshUser: string;
  sshUseKey: boolean;
  sshPassword: string;
  /** '' on edit = keep the stored private key. */
  sshPrivateKey: string;
  readOnly: boolean;
  /** '' enters with a password or a key. */
  identity: CloudIdentity | '';
  /** pgsql/mysql only — options.ssl_mode, ssl_ca and ssl_cert. The key goes in credentials. */
  sslMode: SslMode;
  sslCa: string;
  sslCert: string;
  /** sqlsrv only — mapped onto options.encrypt. */
  encrypt: boolean;
  /** sqlsrv only — mapped onto options.trust_server_certificate. */
  trustServerCertificate: boolean;
  /** clickhouse, trino, spark and druid — mapped onto options.secure (https instead of http). */
  secure: boolean;
  /**
   * bigquery/snowflake only — the credential FILE (service-account JSON / RSA
   * private key). '' on edit = keep the stored one.
   */
  credentials: string;
  /** bigquery only — mapped onto options.project_id. */
  projectId: string;
  /** bigquery and athena — mapped onto options.location (the region). */
  location: string;
  /** bigquery only — options.max_bytes_billed, the per-query cost ceiling. */
  maxBytesBilled: string;
  /** pgsql, redshift, vertica, snowflake, oracle, trino and databricks — mapped onto options.schema. */
  schema: string;
  /** snowflake, databricks and athena (its workgroup) — mapped onto options.warehouse. */
  warehouse: string;
  /** athena only — mapped onto options.results. */
  results: string;
  /** snowflake and firebird — mapped onto options.role. */
  role: string;
  /** oracle only — mapped onto options.name_type. */
  nameType: 'service' | 'sid';
  /** firebird only — mapped onto options.charset, which 'auto' leaves out. */
  charset: 'auto' | FirebirdCharset;
  /** mongodb only — 'srv' is mapped onto options.srv. */
  addressType: 'server' | 'srv';
  /** mongodb only — mapped onto options.auth_database. */
  authDatabase: string;
  /** One name in each line, with * for any text. */
  tablesOnly: string;
  tablesExcept: string;
  /** Null is only when somebody asks. */
  sync: Rhythm | null;
}

export const DEFAULT_PORTS: Record<Engine, number | null> = {
  mysql: 3306,
  pgsql: 5432,
  sqlite: null,
  sqlsrv: 1433,
  clickhouse: 8123,
  // The cloud warehouses are HTTPS APIs on 443; the port is not configurable,
  // so the form never shows one.
  bigquery: null,
  snowflake: null,
  oracle: 1521,
  firebird: 3050,
  redshift: 5439,
  trino: 8080,
  athena: null,
  databricks: null,
  spark: 10000,
  mongodb: 27017,
  motherduck: null,
  druid: 8888,
  vertica: 5433,
  sybase: 5000,
};

/** The engines with a `secure` switch, and the default port that it leads to. */
export const HTTPS_PORTS: Partial<Record<Engine, number>> = {
  clickhouse: 8443,
  trino: 8443,
  spark: 10000,
  druid: 9088,
};

/** The only one that each Druid has. */
export const DRUID_DATABASE = 'druid';

export const DEFAULT_SSH_PORT = 22;

/** The engine's default port, given the `secure` switch. */
export function defaultPortNumberFor(engine: Engine, secure = false): number | null {
  return (secure && HTTPS_PORTS[engine]) || DEFAULT_PORTS[engine];
}

/** Default port as input text ('' for sqlite, which has no port). */
export function defaultPortFor(engine: Engine, secure = false): string {
  const port = defaultPortNumberFor(engine, secure);
  return port === null ? '' : String(port);
}

/** True when the value is one of the engine default ports (i.e. not a user customization). */
export function isDefaultPort(value: string): boolean {
  return [...Object.values(DEFAULT_PORTS), ...Object.values(HTTPS_PORTS)].some(
    (port) => port !== null && String(port) === value,
  );
}

/** What the services that enter with a key or a token cannot do without. */
const CLOUD_REQUIRED: Partial<
  Record<
    Engine,
    Partial<Record<'host' | 'location' | 'warehouse' | 'username' | 'password', CloudMessage>>
  >
> = {
  athena: {
    location: 'validation.regionRequired',
    username: 'validation.accessKeyRequired',
    password: 'validation.secretRequired',
  },
  databricks: {
    host: 'validation.workspaceRequired',
    warehouse: 'validation.warehouseRequired',
    password: 'validation.tokenRequired',
  },
  motherduck: {
    host: 'validation.hostRequired',
    password: 'validation.tokenRequired',
  },
};
type CloudMessage =
  | 'validation.hostRequired'
  | 'validation.regionRequired'
  | 'validation.accessKeyRequired'
  | 'validation.secretRequired'
  | 'validation.workspaceRequired'
  | 'validation.warehouseRequired'
  | 'validation.tokenRequired';

function isValidPort(value: string): boolean {
  if (value === '') return true;
  if (!/^\d+$/.test(value)) return false;
  const port = Number(value);
  return port >= 1 && port <= 65535;
}

/**
 * `t` must be bound to the 'connections' namespace.
 *
 * `hasStoredCredentials` mirrors the secret semantics of the password fields:
 * on edit, a blank credential means "keep the stored one", so it is only
 * REQUIRED when nothing is stored yet.
 */
export function connectionFormSchema(
  t: TFunction<'connections'>,
  hasStoredCredentials = false,
  hasStoredPassword = false,
) {
  const port = z.string().refine(isValidPort, t('validation.portInvalid'));

  return z
    .object({
      name: z.string().trim().min(1, t('validation.nameRequired')),
      engine: z.enum(DATA_SOURCE_ENGINES),
      mode: z.enum(DATA_SOURCE_MODES),
      host: z.string(),
      port,
      database: z.string().trim().min(1, t('validation.databaseRequired')),
      username: z.string(),
      password: z.string(),
      sshHost: z.string(),
      sshPort: port,
      sshUser: z.string(),
      sshUseKey: z.boolean(),
      sshPassword: z.string(),
      sshPrivateKey: z.string(),
      readOnly: z.boolean(),
      identity: z.enum(['', 'aws', 'google', 'azure']),
      sslMode: z.enum(SSL_MODES),
      sslCa: z.string(),
      sslCert: z.string(),
      encrypt: z.boolean(),
      trustServerCertificate: z.boolean(),
      secure: z.boolean(),
      credentials: z.string(),
      projectId: z.string(),
      location: z.string(),
      maxBytesBilled: z.string(),
      schema: z.string(),
      warehouse: z.string(),
      results: z.string(),
      role: z.string(),
      nameType: z.enum(['service', 'sid']),
      charset: z.enum(['auto', ...FIREBIRD_CHARSETS]),
      addressType: z.enum(['server', 'srv']),
      authDatabase: z.string(),
      tablesOnly: z.string(),
      tablesExcept: z.string(),
      sync: z.custom<Rhythm | null>(() => true),
    })
    .superRefine((values, ctx) => {
      if (values.engine === 'sqlite') return;

      if (values.engine === 'bigquery') {
        // The project may be omitted — the service-account key carries one —
        // but the dataset and the key itself cannot be guessed.
        if (values.identity !== '' && !values.projectId.trim()) {
          ctx.addIssue({
            code: 'custom',
            path: ['projectId'],
            message: t('validation.projectRequired'),
          });
        }
        if (values.identity === '' && values.credentials.trim() === '' && !hasStoredCredentials) {
          ctx.addIssue({
            code: 'custom',
            path: ['credentials'],
            message: t('validation.credentialsRequired'),
          });
        }
        if (values.maxBytesBilled !== '' && !/^\d+$/.test(values.maxBytesBilled)) {
          ctx.addIssue({
            code: 'custom',
            path: ['maxBytesBilled'],
            message: t('validation.maxBytesBilledInvalid'),
          });
        }
        return;
      }

      if (values.engine === 'snowflake') {
        if (!values.host.trim()) {
          ctx.addIssue({
            code: 'custom',
            path: ['host'],
            message: t('validation.accountRequired'),
          });
        }
        if (!values.username.trim()) {
          ctx.addIssue({
            code: 'custom',
            path: ['username'],
            message: t('validation.usernameRequired'),
          });
        }
        if (values.credentials.trim() === '' && !hasStoredCredentials) {
          ctx.addIssue({
            code: 'custom',
            path: ['credentials'],
            message: t('validation.privateKeyRequired'),
          });
        }
        return;
      }

      const required = CLOUD_REQUIRED[values.engine];
      if (required) {
        for (const [field, message] of Object.entries(required)) {
          const name = field as keyof typeof required;
          if (values[name].trim() === '' && !(name === 'password' && hasStoredPassword)) {
            ctx.addIssue({ code: 'custom', path: [name], message: t(message) });
          }
        }
        return;
      }

      if (!values.host.trim()) {
        ctx.addIssue({ code: 'custom', path: ['host'], message: t('validation.hostRequired') });
      }
      // A MongoDB or a Druid inside a network often has no users.
      if (!values.username.trim() && !['mongodb', 'druid'].includes(values.engine)) {
        ctx.addIssue({
          code: 'custom',
          path: ['username'],
          message: t('validation.usernameRequired'),
        });
      }

      if (
        hasSslModes(values.engine) &&
        sslUses(values.sslMode).certificate &&
        values.sslCert.trim() !== '' &&
        values.credentials.trim() === '' &&
        !hasStoredCredentials
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['credentials'],
          message: t('validation.privateKeyRequired'),
        });
      }

      if (values.mode === 'ssh') {
        if (!values.sshHost.trim()) {
          ctx.addIssue({
            code: 'custom',
            path: ['sshHost'],
            message: t('validation.sshHostRequired'),
          });
        }
        if (!values.sshUser.trim()) {
          ctx.addIssue({
            code: 'custom',
            path: ['sshUser'],
            message: t('validation.sshUserRequired'),
          });
        }
      }
    });
}

export function emptyConnectionValues(): ConnectionFormValues {
  return {
    name: '',
    engine: 'mysql',
    mode: 'direct',
    host: '',
    port: defaultPortFor('mysql'),
    database: '',
    username: '',
    password: '',
    sshHost: '',
    sshPort: String(DEFAULT_SSH_PORT),
    sshUser: '',
    sshUseKey: false,
    sshPassword: '',
    sshPrivateKey: '',
    readOnly: true,
    identity: '',
    sslMode: 'prefer',
    sslCa: '',
    sslCert: '',
    encrypt: true,
    trustServerCertificate: false,
    secure: false,
    credentials: '',
    projectId: '',
    location: '',
    maxBytesBilled: '',
    schema: '',
    warehouse: '',
    results: '',
    role: '',
    nameType: 'service',
    charset: 'auto',
    addressType: 'server',
    authDatabase: '',
    tablesOnly: '',
    tablesExcept: '',
    sync: { kind: 'interval', minutes: 360 },
  };
}

const lines = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

/** Edit-mode defaults — secrets always start blank ("keep current"). */
export function valuesFromDatasource(dataSource: DataSource): ConnectionFormValues {
  return {
    name: dataSource.name,
    // The lake has no form: its page sends people to /lake.
    engine: dataSource.engine as Engine,
    mode: dataSource.mode,
    host: dataSource.host ?? '',
    port: dataSource.port === null ? '' : String(dataSource.port),
    database: dataSource.database,
    username: dataSource.username ?? '',
    password: '',
    sshHost: dataSource.sshHost ?? '',
    sshPort: dataSource.sshPort === null ? String(DEFAULT_SSH_PORT) : String(dataSource.sshPort),
    sshUser: dataSource.sshUser ?? '',
    sshUseKey: dataSource.sshUseKey,
    sshPassword: '',
    sshPrivateKey: '',
    readOnly: dataSource.readOnly,
    identity: dataSource.options?.cloud_identity ?? '',
    sslMode:
      dataSource.options?.ssl_mode ?? (dataSource.engine === 'oracle' ? 'disable' : 'prefer'),
    sslCa: dataSource.options?.ssl_ca ?? '',
    sslCert: dataSource.options?.ssl_cert ?? '',
    encrypt: dataSource.options?.encrypt !== false,
    trustServerCertificate: dataSource.options?.trust_server_certificate === true,
    secure: dataSource.options?.secure === true,
    credentials: '',
    projectId: dataSource.options?.project_id ?? '',
    location: dataSource.options?.location ?? '',
    maxBytesBilled:
      dataSource.options?.max_bytes_billed === undefined
        ? ''
        : String(dataSource.options.max_bytes_billed),
    schema: dataSource.options?.schema ?? '',
    warehouse: dataSource.options?.warehouse ?? '',
    results: dataSource.options?.results ?? '',
    role: dataSource.options?.role ?? '',
    nameType: dataSource.options?.name_type ?? 'service',
    charset: dataSource.options?.charset ?? 'auto',
    addressType: dataSource.options?.srv === true ? 'srv' : 'server',
    authDatabase: dataSource.options?.auth_database ?? '',
    tablesOnly: dataSource.tables.only.join('\n'),
    tablesExcept: dataSource.tables.except.join('\n'),
    sync: dataSource.sync.kind === 'manual' ? null : dataSource.sync,
  };
}

/**
 * Values → API payload. Secrets are only included when the user typed one
 * (blank = keep). sqlite forces direct mode and nulls network fields so a
 * mysql→sqlite edit cleans up after itself.
 */
export function toDatasourcePayload(values: ConnectionFormValues): DataSourcePayload {
  const sqlite = values.engine === 'sqlite';
  const warehouse = isWarehouseEngine(values.engine);
  // No host to tunnel to on a cloud warehouse: they are public HTTPS APIs.
  const ssh = !sqlite && !warehouse && values.identity === '' && values.mode === 'ssh';
  // BigQuery is ONE global endpoint keyed by project; Snowflake keeps the
  // account identifier in `host` but has no configurable port.
  const srv = values.engine === 'mongodb' && values.addressType === 'srv';
  const hostless = sqlite || values.engine === 'bigquery';
  const noHost = hostless || values.engine === 'athena'; // its region says where it is

  const payload: DataSourcePayload = {
    name: values.name.trim(),
    engine: values.engine,
    mode: ssh ? 'ssh' : 'direct',
    database: values.engine === 'druid' ? DRUID_DATABASE : values.database.trim(),
    readOnly: values.readOnly,
    host: noHost ? null : values.host.trim() || null,
    port:
      sqlite || warehouse || srv
        ? null
        : values.port === ''
          ? defaultPortNumberFor(values.engine, values.secure)
          : Number(values.port),
    username: hostless ? null : values.username.trim() || null,
    tables: { only: lines(values.tablesOnly), except: lines(values.tablesExcept) },
  };

  // BigQuery authenticates with the key file alone; Snowflake keeps `password`
  // for the PASSPHRASE of an encrypted private key.
  if (!sqlite && values.engine !== 'bigquery' && values.identity === '' && values.password !== '') {
    payload.password = values.password;
  }

  // Same secret semantics as the password: blank = keep the stored credential,
  // so the key is simply left out of the payload.
  const shows =
    hasSslModes(values.engine) &&
    sslUses(values.sslMode).certificate &&
    values.sslCert.trim() !== '';
  if (((warehouse && values.identity === '') || shows) && values.credentials.trim() !== '') {
    payload.credentials = values.credentials.trim();
  }

  // Only the engines that HAVE options write `options`: leaving it untouched
  // on the others keeps any unrelated key a future engine stores there.
  if (hasSslModes(values.engine)) {
    payload.options = {
      ssl_mode: values.sslMode,
      ...(sslUses(values.sslMode).authority && values.sslCa.trim() !== ''
        ? { ssl_ca: values.sslCa.trim() }
        : {}),
      ...(shows ? { ssl_cert: values.sslCert.trim() } : {}),
      ...(values.engine === 'oracle'
        ? { name_type: values.nameType, schema: values.schema.trim() }
        : {}),
      ...(['pgsql', 'redshift', 'vertica'].includes(values.engine)
        ? { schema: values.schema.trim() }
        : {}),
      ...(values.engine === 'mongodb' ? { srv, auth_database: values.authDatabase.trim() } : {}),
    };
  } else if (values.engine === 'firebird') {
    payload.options = {
      role: values.role.trim(),
      ...(values.charset === 'auto' ? {} : { charset: values.charset }),
    };
  } else if (values.engine === 'sqlsrv' || values.engine === 'sybase') {
    payload.options = {
      encrypt: values.encrypt,
      trust_server_certificate: values.trustServerCertificate,
    };
  } else if (['clickhouse', 'spark', 'druid'].includes(values.engine)) {
    payload.options = { secure: values.secure };
  } else if (values.engine === 'trino') {
    payload.options = { secure: values.secure, schema: values.schema.trim() };
  } else if (values.engine === 'athena') {
    payload.options = {
      location: values.location.trim(),
      warehouse: values.warehouse.trim(),
      results: values.results.trim(),
    };
  } else if (values.engine === 'databricks') {
    payload.options = { warehouse: values.warehouse.trim(), schema: values.schema.trim() };
  } else if (values.engine === 'bigquery') {
    payload.options = {
      project_id: values.projectId.trim(),
      location: values.location.trim(),
      // Blank means "use the instance default" — never "unlimited".
      ...(values.maxBytesBilled === '' ? {} : { max_bytes_billed: Number(values.maxBytesBilled) }),
    };
  } else if (values.engine === 'snowflake') {
    payload.options = {
      schema: values.schema.trim(),
      warehouse: values.warehouse.trim(),
      role: values.role.trim(),
    };
  }

  if (values.identity !== '') {
    payload.options = { ...payload.options, cloud_identity: values.identity };
  }

  if (ssh) {
    payload.sshHost = values.sshHost.trim();
    payload.sshPort = values.sshPort === '' ? DEFAULT_SSH_PORT : Number(values.sshPort);
    payload.sshUser = values.sshUser.trim();
    payload.sshUseKey = values.sshUseKey;
    if (values.sshUseKey) {
      if (values.sshPrivateKey !== '') payload.sshPrivateKey = values.sshPrivateKey;
    } else if (values.sshPassword !== '') {
      payload.sshPassword = values.sshPassword;
    }
  }

  return payload;
}
