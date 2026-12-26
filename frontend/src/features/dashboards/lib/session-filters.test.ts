// @vitest-environment jsdom
import { beforeEach, expect, it } from 'vitest';
import type { DashboardFilterDef } from '../types';
import { rememberFilters, sessionFilters } from './session-filters';

const uf: DashboardFilterDef = { key: 'uf', label: 'UF', type: 'text', session: true };
const city: DashboardFilterDef = { key: 'city', label: 'Cidade', type: 'text' };

beforeEach(() => sessionStorage.clear());

it('keeps only the filters that go along, for one person in one organization', () => {
  rememberFilters('me.org', [uf, city], { uf: 'SP', city: 'Santos' });
  expect(sessionFilters('me.org', [uf, { ...city, session: true }])).toEqual({ uf: 'SP' });
  expect(sessionFilters('me.other', [uf])).toEqual({});
});

it('leaves out what is not an option in the next dashboard', () => {
  rememberFilters('me.org', [uf], { uf: 'SP' });
  const few = { ...uf, type: 'select' as const, options: [{ value: 'RJ', label: 'RJ' }] };
  expect(sessionFilters('me.org', [few])).toEqual({});
});

it('says nothing about a filter that nobody touched, and tells when one was cleared', () => {
  rememberFilters('me.org', [uf], {});
  expect(sessionFilters('me.org', [uf])).toEqual({});
  rememberFilters('me.org', [uf], { uf: 'SP' });
  rememberFilters('me.org', [uf], {});
  expect(sessionFilters('me.org', [uf])).toEqual({ uf: '' });
});

it('survives something else under its name', () => {
  sessionStorage.setItem('md.filters.me.org', '[1');
  expect(sessionFilters('me.org', [uf])).toEqual({});
  sessionStorage.setItem('md.filters.me.org', '{"uf":{"a":1}}');
  expect(sessionFilters('me.org', [uf])).toEqual({});
});
