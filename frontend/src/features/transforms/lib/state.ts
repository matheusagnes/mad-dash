import type { Transform } from '../types';

export type State = 'ok' | 'empty' | 'running' | 'failed';

export const isRunning = (made: Transform) =>
  ['waiting', 'reading', 'publishing'].includes(made.lastRun?.status ?? '');

export function stateOf(made: Transform): State {
  if (isRunning(made)) return 'running';
  if (made.lastRun?.status === 'failed') return 'failed';
  return made.publishedAt === null ? 'empty' : 'ok';
}

/** A name that a table can have: small letters without accents, digits and _. */
export const tableNameOf = (label: string) =>
  label
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .replace(/^(?=\d)/, 't_')
    .slice(0, 60);
