/**
 * Reads the address of a database as other programs write it, to fill in the form. It never
 * leaves the browser: what it has of secret goes to the password field, and nowhere else.
 *
 * - URLs: postgres://user:password@host:5432/database?sslmode=require
 * - JDBC: jdbc:sybase:Tds:host:5000/database, jdbc:sqlserver://host:1433;databaseName=sales;encrypt=true
 * - pairs: Server=host,1433;Database=sales;User Id=reader;Password=… and host=… dbname=…
 */
import { DRUID_DATABASE, type ConnectionFormValues } from '../schemas';
import { SSL_MODES, type Engine, type SslMode } from '../types';

export type ReadConnection = Partial<ConnectionFormValues> & { engine: Engine };

const SCHEMES: Record<string, Engine> = {
  postgres: 'pgsql',
  postgresql: 'pgsql',
  redshift: 'redshift',
  mysql: 'mysql',
  mysql2: 'mysql',
  mariadb: 'mysql',
  sqlserver: 'sqlsrv',
  mssql: 'sqlsrv',
  clickhouse: 'clickhouse',
  clickhouses: 'clickhouse',
  oracle: 'oracle',
  firebird: 'firebird',
  firebirdsql: 'firebird',
  trino: 'trino',
  mongodb: 'mongodb',
  'mongodb+srv': 'mongodb',
  hive2: 'spark',
  vertica: 'vertica',
  sqlite: 'sqlite',
};

export function readConnectionString(text: string): ReadConnection | null {
  const whole = text.trim().replace(/^(["'])(.*)\1$/s, '$2');
  const plain = whole.replace(/^jdbc:/i, '');
  const oracle = /^oracle:thin:(?:([^/@]*)\/([^@]*))?@(.+)$/i.exec(plain);
  if (oracle) return readOracle(oracle[3] ?? '', oracle[1], oracle[2]);
  const sybase = /^(?:sybase:Tds|jtds:sybase):(?:\/\/)?(.+)$/i.exec(plain);
  if (sybase) return readUrl(`sybase://${sybase[1]}`, 'sybase');
  const druid = /^avatica:remote:(?:.*;)?url=(https?):\/\/([^/;]+)/i.exec(plain);
  if (druid) return readUrl(`druid://${druid[2]}/${DRUID_DATABASE}?protocol=${druid[1]}`, 'druid');
  const scheme = /^([a-z][a-z0-9+]*):/i.exec(plain)?.[1]?.toLowerCase();
  if (scheme === 'sqlite') {
    const path = decode(plain.slice(7).replace(/^\/\/(?=\/)/, ''));
    return path ? { engine: 'sqlite', database: path } : null;
  }
  const engine = scheme && SCHEMES[scheme];
  if (engine && plain.includes('://')) {
    return engine === 'sqlsrv' && plain.includes(';')
      ? readSemicolons(plain)
      : readUrl(plain, engine);
  }
  return readPairs(whole);
}

/** The parts of a URL. Passwords have letters that `URL` refuses, so it is not used. */
function readUrl(text: string, engine: Engine): ReadConnection | null {
  const rest = text.slice(text.indexOf('://') + 3);
  const [before = '', query = ''] = splitAt(rest, rest.indexOf('?', rest.lastIndexOf('@') + 1));
  const at = before.lastIndexOf('@');
  const login = at >= 0 ? before.slice(0, at) : '';
  const place = before.slice(at + 1);
  const [server = '', path = ''] = splitAt(place, place.indexOf('/'));
  // A group of servers has more than one address, and the first one answers for all.
  const { host, port } = readHost(server.split(',')[0] ?? '');
  if (!host) return null;
  const settings = new Map(
    [...new URLSearchParams(query.replaceAll(';', '&'))].map(([key, value]) => [
      key.toLowerCase(),
      value,
    ]),
  );
  const [user = '', password = ''] = splitAt(login, login.indexOf(':'));
  const read: ReadConnection = {
    engine,
    host,
    port,
    database: decode(path.split(';')[0] ?? '') || settings.get('database') || '',
    username: decode(user) || settings.get('user') || '',
    password: decode(password) || settings.get('password') || '',
  };
  addSettings(read, settings, text);
  return read;
}

function addSettings(read: ReadConnection, settings: Map<string, string>, text: string) {
  const { engine } = read;
  const on = (...names: string[]) =>
    names.some((name) => /^(true|1)$/i.test(settings.get(name) ?? ''));
  if (['pgsql', 'redshift', 'vertica', 'mysql'].includes(engine)) {
    const mode = (settings.get('sslmode') ?? settings.get('ssl-mode') ?? '')
      .toLowerCase()
      .replaceAll('_', '-');
    const known: Record<string, SslMode> = {
      allow: 'prefer',
      preferred: 'prefer',
      required: 'require',
      disabled: 'disable',
      'verify-identity': 'verify-full',
    };
    const chosen = known[mode] ?? (SSL_MODES.find((one) => one === mode) || undefined);
    if (chosen) read.sslMode = chosen;
    else if (on('ssl', 'usessl', 'requiressl')) read.sslMode = 'require';
  }
  if (engine === 'mongodb') {
    read.addressType = /^mongodb\+srv:/i.test(text) ? 'srv' : 'server';
    read.authDatabase = settings.get('authsource') ?? '';
    if (on('tls', 'ssl')) read.sslMode = 'verify-full';
  }
  if (engine === 'clickhouse' || engine === 'trino' || engine === 'spark' || engine === 'druid') {
    read.secure =
      on('ssl', 'secure') || /^clickhouses:/i.test(text) || settings.get('protocol') === 'https';
  }
  if (engine === 'trino') {
    const [catalog = '', schema = ''] = (read.database ?? '').split('/');
    read.database = catalog;
    read.schema = schema;
  }
  if (engine === 'sybase') read.encrypt = on('enable_ssl', 'ssl');
  if (engine === 'firebird' && settings.get('role')) read.role = settings.get('role');
}

/** jdbc:sqlserver://host\instance:1433;databaseName=…;user=…;password={…} */
function readSemicolons(text: string): ReadConnection | null {
  const [address = '', rest = ''] = splitAt(
    text.slice(text.indexOf('://') + 3),
    text.slice(text.indexOf('://') + 3).indexOf(';'),
  );
  return fromPairs(pairs(rest, ';'), address.replace('/', ''));
}

/** Server=…;Database=… as in .NET and ODBC, or host=… dbname=… as in libpq. */
function readPairs(text: string): ReadConnection | null {
  const semicolons = text.includes(';');
  const found = pairs(text, semicolons ? ';' : ' ');
  if (!semicolons && found.has('host') && (found.has('dbname') || found.has('user'))) {
    const read: ReadConnection = {
      engine: 'pgsql',
      host: found.get('host'),
      port: found.get('port') ?? '',
      database: found.get('dbname') ?? '',
      username: found.get('user') ?? '',
      password: found.get('password') ?? '',
    };
    addSettings(read, found, text);
    return read;
  }
  return fromPairs(found, '');
}

function fromPairs(found: Map<string, string>, address: string): ReadConnection | null {
  const first = (...names: string[]) => names.map((name) => found.get(name)).find(Boolean) ?? '';
  const server =
    address || first('server', 'data source', 'host', 'address', 'addr', 'network address');
  // Only what all of them say, because MySQL and PostgreSQL write the same names too.
  const driver = first('driver', 'provider').toLowerCase();
  const engine: Engine = /mysql|maria/.test(driver)
    ? 'mysql'
    : /postgres/.test(driver) || (!address && found.has('host') && found.has('username'))
      ? 'pgsql'
      : /oracle/.test(driver)
        ? 'oracle'
        : /firebird/.test(driver)
          ? 'firebird'
          : 'sqlsrv';
  const { host, port } = readHost(server.replace(/^tcp:/i, '').replace(',', ':'));
  const database = first('database', 'initial catalog', 'databasename', 'dbname');
  if (!host || !(database || address)) return null;
  const read: ReadConnection = {
    engine,
    host: host.split('\\')[0],
    port: port || first('port', 'portnumber'),
    database,
    username: first('user id', 'uid', 'user', 'username', 'user name'),
    password: first('password', 'pwd'),
  };
  if (engine === 'sqlsrv') {
    const yes = (value: string) => /^(true|yes|1|mandatory|strict)$/i.test(value);
    read.encrypt = found.has('encrypt') ? yes(first('encrypt')) : true;
    read.trustServerCertificate = yes(first('trustservercertificate', 'trust server certificate'));
  }
  return read;
}

/** @//host:1521/service, @host:1521/service and @host:1521:SID */
function readOracle(place: string, user = '', password = ''): ReadConnection | null {
  const found = /^(?:\/\/)?([^:/]+)(?::(\d+))?([:/])(.+)$/.exec(place);
  if (!found) return null;
  return {
    engine: 'oracle',
    host: found[1],
    port: found[2] ?? '',
    database: found[4],
    nameType: found[3] === ':' ? 'sid' : 'service',
    username: decode(user),
    password,
  };
}

/** Values can be in quotes or, in ODBC, in braces, with the separator inside of them. */
function pairs(text: string, separator: ';' | ' '): Map<string, string> {
  const value = separator === ';' ? '[^;]*' : '[^\\s]*';
  const pattern = new RegExp(`([\\w ]+?)\\s*=\\s*(\\{[^}]*\\}|'[^']*'|"[^"]*"|${value})`, 'g');
  return new Map(
    [...text.matchAll(pattern)].map(([, name = '', found = '']) => [
      name.trim().toLowerCase(),
      found.trim().replace(/^(['"{])(.*)(['"}])$/s, '$2'),
    ]),
  );
}

function readHost(text: string): { host: string; port: string } {
  const found = /^(\[[^\]]+\]|[^:]*)(?::(\d+))?$/.exec(text);
  return { host: (found?.[1] ?? '').replace(/^\[|\]$/g, ''), port: found?.[2] ?? '' };
}

function splitAt(text: string, position: number): [string, string] {
  return position < 0 ? [text, ''] : [text.slice(0, position), text.slice(position + 1)];
}

function decode(text: string): string {
  try {
    return decodeURIComponent(text);
  } catch {
    return text; // a password with a % that nobody escaped
  }
}
