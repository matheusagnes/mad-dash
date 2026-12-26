import { describe, expect, it } from 'vitest';
import type { SchemaTable } from '@/features/datasources/types';
import { draftFrom, draftOf, isSuggested, treatmentsFor, wishOf } from '../lib/draft';
import { makeOffer, makeTable } from './fixtures';

describe('what is chosen for somebody who only goes on', () => {
  it('leaves what is personal out, and copies what changed by the date that says so', () => {
    const wish = wishOf(draftOf(makeOffer('pedidos_itens')), null);
    expect(wish).toMatchObject({
      label: 'Pedidos itens',
      mode: 'changed',
      changedColumn: 'updated_at',
    });
    expect(wish.columns.find((column) => column.name === 'email')).toEqual({
      name: 'email',
      treatment: 'leave_out',
      personal: 'email',
    });
    expect(wish.checks.map((check) => check.kind)).toEqual(['unique', 'drop']);
  });

  it('copies everything when a date only says when a row was made', () => {
    expect(wishOf(draftOf(makeOffer('a', { marks: ['created_at'] })), null).mode).toBe('whole');
  });
});

describe('without what tells the rows apart', () => {
  it('neither copies only what changed nor looks for repeated rows', () => {
    const draft = draftOf(makeOffer('clientes'));
    draft.columns = draft.columns.map((column) =>
      column.name === 'id' ? { ...column, treatment: 'leave_out' } : column,
    );
    const wish = wishOf(draft, null);
    expect(wish).toMatchObject({ mode: 'whole', changedColumn: null });
    expect(wish.checks.map((check) => check.kind)).toEqual(['drop']);
  });
});

describe('editing a copy', () => {
  it('copies everything when the date of change is gone, and does not take another column for it', () => {
    const offer = makeOffer('clientes', { marks: ['id', 'born_at'] });
    offer.columns = offer.columns.filter((column) => column.name !== 'updated_at');
    expect(wishOf(draftFrom(makeTable(), offer), null)).toMatchObject({
      mode: 'whole',
      changedColumn: null,
    });
  });

  it('leaves a column that is new at the origin out, and keeps the checks that are not on the screen', () => {
    const offer = makeOffer('clientes');
    offer.columns.push({
      name: 'cpf',
      native: 'text',
      type: 'VARCHAR',
      personal: '',
      treatment: '',
    });
    const rows = { id: 'two', kind: 'rows', columns: [], limit: 10, holds: true } as const;
    const wish = wishOf(draftFrom(makeTable({ checks: [{ ...rows, columns: [] }] }), offer), null);
    expect(wish.columns.at(-1)).toEqual({ name: 'cpf', treatment: 'leave_out', personal: null });
    expect(wish.checks).toEqual([rows]);
  });
});

it('only lets an administrator copy personal data as it is', () => {
  expect(treatmentsFor('email', false)).not.toContain('keep');
  expect(treatmentsFor('email', true)).toContain('keep');
  expect(treatmentsFor('secret', false)).toEqual(['leave_out']);
  expect(treatmentsFor('health', false)).not.toContain('mask');
});

it('suggests the tables of the business, and not the ones of the system', () => {
  const table = (name: string, rowCount: number | null = 10) =>
    ({
      name,
      rowCount,
      columns: [
        { name: 'id', type: 'bigint', isPrimary: true },
        { name: 'made', type: 'datetime', isPrimary: false },
      ],
      indexes: [],
    }) as unknown as SchemaTable;
  expect(isSuggested(table('pedidos'))).toBe(true);
  expect(isSuggested(table('catalogo'))).toBe(true);
  for (const name of ['log_acesso', 'failed_jobs', 'pedidos_backup']) {
    expect(isSuggested(table(name)), name).toBe(false);
  }
  expect(isSuggested(table('vazia', 0))).toBe(false);
});

it('sends the key only where somebody chooses it', () => {
  expect(wishOf(draftOf(makeOffer('a')), null).key).toBeNull();
  const offer = makeOffer('a', { key: [], keyChoices: ['id', 'email'] });
  expect(wishOf(draftOf(offer), null)).toMatchObject({ key: [], mode: 'whole' });
  // The one that the table has stays, and not what would be guessed today.
  expect(wishOf(draftFrom(makeTable({ key: ['id'] }), offer), null)).toMatchObject({
    key: ['id'],
    mode: 'changed',
  });
});
