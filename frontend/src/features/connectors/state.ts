import type { TFunction } from 'i18next';
import { isOpen, type Account } from './api';

export type AccountState =
  'paused' | 'reconnect' | 'reading' | 'waiting' | 'failed' | 'ok' | 'none';

/** One word for all the tables of an account, the most urgent first. */
export function stateOf(account: Account): AccountState {
  if (!account.enabled) return 'paused';
  if (account.connection.status === 'reconnect') return 'reconnect';
  const runs = account.tables.filter((table) => table.enabled).map((table) => table.lastRun);
  if (runs.some((run) => run?.status === 'reading')) return 'reading';
  if (runs.some((run) => run?.status === 'waiting')) return 'waiting';
  if (runs.some((run) => run?.status === 'failed')) return 'failed';
  return account.tables.some((table) => table.syncedAt !== null) ? 'ok' : 'none';
}

/** When all of the account was up to date: the oldest of its tables. */
export function updatedAt(account: Account): string | null {
  const times = account.tables.filter((table) => table.enabled).map((table) => table.syncedAt);
  if (times.length === 0 || times.includes(null)) return null;
  return (times as string[]).reduce((oldest, one) => (one < oldest ? one : oldest));
}

export const isReading = (account: Account) =>
  account.tables.some((table) => isOpen(table.lastRun));

/** The name of a table or of a column. What a person named has no translation. */
export const titleOf = (name: string, t: TFunction) =>
  t(`connectors:names.${name}`, { defaultValue: name.replaceAll('_', ' ') });
