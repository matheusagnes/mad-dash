import { expect, it } from 'vitest';
import { readAddress, writeAddress } from './address';
import { fillAddress, groupsOf, inBar, inCard, typedIn } from './filters';

const uf = { key: 'uf', label: 'UF', type: 'select', options: [{ value: 'SP', label: 'SP' }] };
const ids = { key: 'ids', label: 'Pedidos', type: 'id', multiple: true };
const theme = { key: 'theme', label: 'Tema', type: 'text' };
const tabs = [
  { id: 't1', title: 'Resumo' },
  { id: 't2', title: 'Por loja' },
];
const read = (search: string, defs = [uf, ids, theme] as Parameters<typeof readAddress>[1]) =>
  readAddress(new URLSearchParams(search), defs, tabs);

it('sets up a dashboard by its address, and writes the same address back', () => {
  const values = { uf: 'SP', ids: '1,2', theme: 'Festa' };
  const address = writeAddress('https://bi.example/dashboards/1', values, [uf, ids, theme], 't2');
  expect(read(new URL(address).search)).toEqual({ values, tab: 't2', theme: null });
  expect(read('?tab=por LOJA&theme=dark')).toEqual({ values: {}, tab: 't2', theme: 'dark' });
});

it('leaves out what the dashboard does not have, does not offer or does not let change', () => {
  expect(read('?uf=XX&other=1&tab=9&theme=<img>')).toEqual({ values: {}, tab: null, theme: null });
  expect(read('?uf=SP', [{ ...uf, locked: true }]).values).toEqual({});
  expect(read('?filters={"uf":{"a":1}}').values).toEqual({});
  expect(read('?filters=nothing').values).toEqual({});
});

it('puts a value in an address as one piece of it, and never in the name of the site', () => {
  const values = { uf: 'SP&admin=1#<img src=x onerror=alert(1)>' };
  const filled = fillAddress('https://erp.example/o/{{uf}}?u={{ uf }}&x={{gone}}', [uf], values);
  const { hostname, searchParams } = new URL(filled);
  expect(hostname).toBe('erp.example');
  expect([...searchParams.keys()]).toEqual(['u', 'x']);
  expect(filled).not.toContain('<');
  expect(fillAddress('https://{{uf}}.example/', [uf], values)).toBe('');
  expect(fillAddress('javascript:alert({{uf}})', [uf], values)).toBe('');
});

it('takes codes out of a column of a spreadsheet, and the places of a list', () => {
  expect(typedIn(ids, ' 10\n11\t10 ; 12,')).toBe('10,11,12');
  expect(typedIn({ ...ids, multiple: false }, ' 10 ')).toBe('10');
  const cities = { key: 'c', label: 'Cidade', type: 'location', multiple: true };
  expect(typedIn(cities, 'São Paulo, Rio de Janeiro')).toBe('São Paulo,Rio de Janeiro');
});

it('keeps the filters under their names, and in a card that is still there', () => {
  const defs = [
    { ...uf, group: 'Onde' },
    { ...ids, in: 'w1' },
    { ...theme, group: 'Onde' },
  ];
  expect(groupsOf(defs).map(({ name, defs }) => [name, defs.length])).toEqual([
    ['Onde', 2],
    ['', 1],
  ]);
  expect(inCard(defs, 'w1').map(({ key }) => key)).toEqual(['ids']);
  expect(inBar(defs, [{ widget: 'w1' }]).map(({ key }) => key)).toEqual(['uf', 'theme']);
  expect(inBar(defs, []).map(({ key }) => key)).toEqual(['uf', 'ids', 'theme']);
});
