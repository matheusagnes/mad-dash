import { expect, it } from 'vitest';
import type { Block } from './types';
import { looseUnit, namedByUnit, withUnit } from './unit';

const bars = (more: object) => ({ type: 'bar', data: [], ...more }) as unknown as Block;
const axisOf = (block: Block) => (namedByUnit(block) as { axes?: { y?: string } }).axes?.y;

it('puts the unit of a chart on its axis, once', () => {
  expect(axisOf(bars({ unit: 'pedidos' }))).toBe('pedidos');
  expect(axisOf(bars({ unit: 'pedidos', axes: { y: 'Total' } }))).toBe('Total');
  // Each number of the axis already has the sign.
  expect(
    axisOf(bars({ unit: 'R$', format: { kind: 'currency', currency: 'BRL' } })),
  ).toBeUndefined();
});

it('keeps the unit beside the title where there is no axis', () => {
  expect(looseUnit(bars({ unit: 'pedidos' }))).toBeUndefined();
  expect(looseUnit({ type: 'donut', data: [], unit: 'pedidos' } as unknown as Block)).toBe(
    'pedidos',
  );
});

it('does not write a unit after an amount', () => {
  expect(withUnit('12', 'pedidos')).toBe('12 pedidos');
  expect(withUnit('R$ 12', 'R$', { kind: 'currency' })).toBe('R$ 12');
});
