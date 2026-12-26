import { describe, expect, it } from 'vitest';
import { readConnectionString } from '../lib/connection-string';

const login = { username: 'ana', password: 's3nha' };

describe('readConnectionString', () => {
  it.each([
    [
      'postgres://ana:s3nha@db.acme.com:6543/vendas?sslmode=verify-full',
      {
        engine: 'pgsql',
        host: 'db.acme.com',
        port: '6543',
        database: 'vendas',
        sslMode: 'verify-full',
      },
    ],
    [
      'jdbc:postgresql://db.acme.com/vendas?user=ana&password=s3nha&ssl=true',
      { engine: 'pgsql', host: 'db.acme.com', port: '', database: 'vendas', sslMode: 'require' },
    ],
    [
      'host=db.acme.com port=5432 dbname=vendas user=ana password=s3nha sslmode=require',
      {
        engine: 'pgsql',
        host: 'db.acme.com',
        port: '5432',
        database: 'vendas',
        sslMode: 'require',
      },
    ],
    [
      'jdbc:vertica://dw.acme.com:5433/vendas?user=ana&password=s3nha',
      { engine: 'vertica', host: 'dw.acme.com', port: '5433', database: 'vendas' },
    ],
    [
      'jdbc:sybase:Tds:erp.acme.com:5000/vendas?user=ana&password=s3nha',
      { engine: 'sybase', host: 'erp.acme.com', port: '5000', database: 'vendas', encrypt: false },
    ],
    [
      'jdbc:jtds:sybase://ana:s3nha@erp:5000/vendas',
      { engine: 'sybase', host: 'erp', port: '5000', database: 'vendas', encrypt: false },
    ],
    [
      'mysql://ana:s3nha@[2001:db8::1]:3306/loja',
      { engine: 'mysql', host: '2001:db8::1', port: '3306', database: 'loja' },
    ],
    [
      'jdbc:sqlserver://srv\\EXPRESS:1433;databaseName=erp;user=ana;password={s3nha};encrypt=true;trustServerCertificate=true',
      {
        engine: 'sqlsrv',
        host: 'srv',
        port: '1433',
        database: 'erp',
        encrypt: true,
        trustServerCertificate: true,
      },
    ],
    [
      'Server=tcp:srv.acme.com,1433;Initial Catalog=erp;User ID=ana;Password=s3nha;Encrypt=False',
      { engine: 'sqlsrv', host: 'srv.acme.com', port: '1433', database: 'erp', encrypt: false },
    ],
    [
      'Driver={MySQL ODBC 8.0 Driver};Server=db;Port=3307;Database=loja;Uid=ana;Pwd=s3nha;',
      { engine: 'mysql', host: 'db', port: '3307', database: 'loja' },
    ],
    [
      'jdbc:oracle:thin:ana/s3nha@erp:1521:ORCL',
      { engine: 'oracle', host: 'erp', port: '1521', database: 'ORCL', nameType: 'sid' },
    ],
    [
      'jdbc:oracle:thin:ana/s3nha@//erp:1521/vendas.acme.com',
      {
        engine: 'oracle',
        host: 'erp',
        port: '1521',
        database: 'vendas.acme.com',
        nameType: 'service',
      },
    ],
    [
      'mongodb+srv://ana:s3nha@loja.abc.mongodb.net/loja?retryWrites=true&authSource=contas',
      {
        engine: 'mongodb',
        host: 'loja.abc.mongodb.net',
        port: '',
        database: 'loja',
        addressType: 'srv',
        authDatabase: 'contas',
      },
    ],
    [
      'mongodb://ana:s3nha@a:27017,b:27018/loja?replicaSet=x&tls=true',
      {
        engine: 'mongodb',
        host: 'a',
        port: '27017',
        database: 'loja',
        addressType: 'server',
        sslMode: 'verify-full',
      },
    ],
    [
      'jdbc:trino://ana:s3nha@lago:443/hive/vendas?SSL=true',
      {
        engine: 'trino',
        host: 'lago',
        port: '443',
        database: 'hive',
        schema: 'vendas',
        secure: true,
      },
    ],
    [
      'jdbc:firebirdsql://ana:s3nha@erp:3050//dados/erp.fdb',
      { engine: 'firebird', host: 'erp', port: '3050', database: '/dados/erp.fdb' },
    ],
  ])('reads %s', (text, want) => {
    expect(readConnectionString(text)).toMatchObject({ ...login, ...want });
  });

  it('takes a password as it is, escaped or not', () => {
    expect(readConnectionString('postgres://ana:a%40b%2F@h/d')?.password).toBe('a@b/');
    expect(readConnectionString('postgres://ana:p@ss?100%/@h/d')?.password).toBe('p@ss?100%/');
  });

  it('reads the file of SQLite', () => {
    expect(readConnectionString('jdbc:sqlite:/data/a.sqlite')).toEqual({
      engine: 'sqlite',
      database: '/data/a.sqlite',
    });
    expect(readConnectionString('sqlite:///data/a.sqlite')).toEqual({
      engine: 'sqlite',
      database: '/data/a.sqlite',
    });
  });

  it.each(['', 'db.acme.com', 'https://acme.com/x', 'senha', 'postgres://', 'a=b;c=d'])(
    'knows nothing of %j',
    (text) => {
      expect(readConnectionString(text)).toBeNull();
    },
  );

  it('reads the address of the router of Druid', () => {
    expect(
      readConnectionString(
        'jdbc:avatica:remote:url=https://druid.acme.com:9088/druid/v2/sql/avatica/;transparent_reconnection=true',
      ),
    ).toMatchObject({
      engine: 'druid',
      host: 'druid.acme.com',
      port: '9088',
      database: 'druid',
      secure: true,
    });
  });
});
