import { describe, expect, it } from 'vitest';
import {
  addAfter,
  addTable,
  beside,
  comesFrom,
  connect,
  freeId,
  inOrder,
  isInText,
  placed,
  readable,
  remove,
  rename,
  type Flow,
} from '../flow/flow';

const flow: Flow = {
  result: 'by_state',
  blocks: [
    { id: 'orders', kind: 'table', from: [] },
    { id: 'customers', kind: 'table', from: [] },
    { id: 'paid', kind: 'filter', from: ['orders'] },
    { id: 'joined', kind: 'join', from: ['paid', 'customers'] },
    { id: 'by_state', kind: 'group', from: ['joined'] },
  ],
};
const from = (all: Flow, id: string) => all.blocks.find((block) => block.id === id)?.from;

describe('the blocks of a table', () => {
  it('begins with a table, which is the result until there is something after it', () => {
    const one = addTable({ blocks: [], result: '' }, 'orders');
    expect(one.result).toBe('orders');
    expect(addTable(one, 'ORDERS')).toBe(one);
    const two = addAfter(one, 'orders', 'filter', 'paid');
    expect(two.result).toBe('paid');
    expect(from(two, 'paid')).toEqual(['orders']);
  });

  it('puts a block between two others, and takes it away again', () => {
    const more = addAfter(flow, 'paid', 'calculate', 'net');
    expect(from(more, 'net')).toEqual(['paid']);
    expect(from(more, 'joined')).toEqual(['net', 'customers']);
    expect(remove(more, 'net')).toEqual(flow);
  });

  it('leaves the text of a SQL block as it is', () => {
    const typed: Flow = {
      result: 'typed',
      blocks: [
        { id: 'orders', kind: 'table', from: [] },
        { id: 'typed', kind: 'sql', from: ['orders'], sql: 'select 1 from orders' },
      ],
    };
    expect(from(addAfter(typed, 'orders', 'filter', 'paid'), 'typed')).toEqual(['orders']);
    expect(isInText(typed, 'ORDERS')).toBe(true);
    expect(isInText(flow, 'orders')).toBe(false);
  });

  it('gives the result to what is before the block that goes away', () => {
    expect(remove(flow, 'by_state').result).toBe('joined');
    expect(from(remove(flow, 'orders'), 'paid')).toEqual([]);
  });

  it('changes a name wherever it is read', () => {
    const named = rename(flow, 'joined', 'with state');
    expect(from(named, 'by_state')).toEqual(['with state']);
    expect(rename(flow, 'by_state', 'final').result).toBe('final');
    expect(freeId(flow, 'Paid')).toBe('Paid_2');
  });

  it('does not offer a circle', () => {
    expect(comesFrom(flow, 'by_state', 'orders')).toBe(true);
    expect(readable(flow, 'paid').map(({ id }) => id)).toEqual(['orders', 'customers']);
    expect(from(connect(flow, 'joined', 1, 'orders'), 'joined')).toEqual(['paid', 'orders']);
  });

  it('places each block after the ones that it reads', () => {
    const at = Object.fromEntries(
      placed(flow).map(({ block, column, row }) => [block.id, [column, row]]),
    );
    expect(at).toEqual({
      orders: [0, 0],
      customers: [0, 1],
      paid: [1, 0],
      joined: [2, 1],
      by_state: [3, 1],
    });
    const circle = connect(flow, 'paid', 0, 'by_state');
    expect(placed(circle)).toHaveLength(5);
    expect(inOrder(circle)).toHaveLength(5);
  });

  it('goes from one to another with the arrows', () => {
    const all = placed(flow);
    expect(beside(all, 'joined', 'ArrowLeft')).toBe('paid');
    expect(beside(all, 'customers', 'ArrowRight')).toBe('paid');
    expect(beside(all, 'orders', 'ArrowDown')).toBe('customers');
    expect(beside(all, 'orders', 'ArrowUp')).toBeNull();
    expect(beside(all, 'by_state', 'ArrowRight')).toBeNull();
  });
});
