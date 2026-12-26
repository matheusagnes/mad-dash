import { expect, it } from 'vitest';
import type { Snippet } from '../api';
import { filled, lengthOf } from '../text';
import { momentOf, wallOf, weekOf, weeksOf } from '../zone';

it('counts a text as each network does', () => {
  expect(lengthOf('olá 🍞', 'letters')).toBe(5);
  expect(lengthOf('olá 🍞', 'utf16')).toBe(6);
  expect(lengthOf('olá 🍞', 'bytes')).toBe(9);
  expect(lengthOf('olá 🍞', 'emojis')).toBe(8);
});

it('puts the words of the customer before the ones of the organization', () => {
  const word = (name: string, text: string, customer: string | null): Snippet => ({
    ulid: name + text,
    kind: 'variable',
    name,
    text,
    customer: customer === null ? null : { ulid: customer, name: customer },
  });
  const words = [word('City', 'Recife', null), word('city', 'Natal', 'a'), word('x', 'y', 'b')];
  expect(filled('Em {{ city }}.', words, 'a')).toBe('Em Natal.');
  expect(filled('Em {{City}}.', words, '')).toBe('Em Recife.');
  expect(filled('{{x}} {{gone}}', words, 'a')).toBe('{{x}} {{gone}}');
});

it('keeps the clock of the organization, also over the change of the hour', () => {
  expect(momentOf('2027-01-31T09:00', 'America/Sao_Paulo')).toBe('2027-01-31T12:00:00.000Z');
  expect(wallOf('2027-01-31T12:00:00Z', 'America/Sao_Paulo')).toBe('2027-01-31T09:00');
  for (const wall of ['2027-03-14T01:30', '2027-03-14T03:30', '2027-11-07T12:00']) {
    expect(wallOf(momentOf(wall, 'America/New_York'), 'America/New_York')).toBe(wall);
  }
});

it('begins the weeks of a month on Sunday', () => {
  expect(weekOf('2027-02-03')).toBe('2027-01-31');
  expect(weeksOf('2027-02-10')[0]).toBe('2027-01-31');
});
