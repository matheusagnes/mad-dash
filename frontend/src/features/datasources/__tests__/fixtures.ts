import type { DataSource } from '../types';

/** Canonical DataSource fixture mirroring toSafeArray(); override per test. */
export function makeDatasource(overrides: Partial<DataSource> = {}): DataSource {
  return {
    ulid: '01J00000000000000000000001',
    name: 'Produção',
    engine: 'mysql',
    mode: 'direct',
    host: 'db.acme.com',
    port: 3306,
    database: 'shop',
    username: 'app',
    sshHost: null,
    sshPort: null,
    sshUser: null,
    sshUseKey: false,
    sync: { kind: 'interval', minutes: 360 },
    syncAt: null,
    tables: { only: [], except: [] },
    readOnly: true,
    restricted: false,
    options: null,
    status: 'online',
    serverVersion: '8.0.36',
    lastCheckedAt: '2026-08-01T12:00:00Z',
    hasPassword: true,
    hasSshKey: false,
    hasCredentials: false,
    createdAt: '2026-07-01T09:00:00Z',
    updatedAt: '2026-08-01T12:00:00Z',
    ...overrides,
  };
}
