import type { LakeRun, LakeState, LakeTable, Offer } from '../types';

export const SOURCE = '01J00000000000000000000001';

export const makeState = (edited: Partial<LakeState> = {}): LakeState => ({
  enabled: true,
  working: true,
  bytes: 62_000_000,
  maxBytes: 1_000_000_000,
  shortestMinutes: 15,
  dataSourceUlid: '01J0000000000000000000LAKE',
  temporary: { limit: 2048, free: 4096, enough: true },
  folder: true,
  ...edited,
});

export const makeOffer = (table: string, edited: Partial<Offer> = {}): Offer => ({
  table,
  rows: 50_000,
  columns: [
    { name: 'id', native: 'bigint', type: 'BIGINT', personal: '', treatment: '' },
    {
      name: 'email',
      native: 'varchar(255)',
      type: 'VARCHAR',
      personal: 'email',
      treatment: 'leave_out',
    },
    { name: 'notes', native: 'text', type: 'VARCHAR', personal: '', treatment: '' },
    { name: 'updated_at', native: 'datetime', type: 'TIMESTAMP', personal: '', treatment: '' },
  ],
  left: ['photo'],
  key: ['id'],
  keyChoices: [],
  charge: null,
  marks: ['created_at', 'updated_at'],
  notes: { notes: ['free_text'] },
  ...edited,
});

export const makeRun = (edited: Partial<LakeRun> = {}): LakeRun => ({
  ulid: '01J0000000000000000000RUN1',
  kind: 'changed',
  status: 'published',
  scheduled: true,
  rowsRead: 120,
  charged: 0,
  receipt: { rows: 50_000, arrived: 120, removed: 0, missing: 0, checks: null },
  error: null,
  readyAt: null,
  startedAt: '2026-12-26T09:00:00Z',
  finishedAt: '2026-12-26T09:01:00Z',
  createdAt: '2026-12-26T09:00:00Z',
  back: false,
  period: null,
  from: null,
  ...edited,
});

export const makeTable = (edited: Partial<LakeTable> = {}): LakeTable => ({
  ulid: '01J000000000000000000TABLE',
  dataSourceUlid: SOURCE,
  sourceTable: 'clientes',
  name: 'clientes',
  label: 'Clientes',
  columns: makeOffer('clientes').columns,
  key: ['id'],
  mode: 'changed',
  changedColumn: 'updated_at',
  checks: [{ id: 'one', kind: 'unique', columns: ['id'], limit: 0, holds: true }],
  schedule: { kind: 'daily', hour: 6, timezone: 'America/Sao_Paulo' },
  nextAt: '2026-12-27T09:00:00Z',
  rows: 50_000,
  bytes: 4_000_000,
  publishedAt: '2026-12-26T09:01:00Z',
  lastRun: makeRun(),
  state: 'ok',
  changes: [],
  keptFrom: null,
  createdAt: '2026-12-20T09:00:00Z',
  updatedAt: '2026-12-26T09:01:00Z',
  ...edited,
});
