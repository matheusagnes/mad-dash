import { createInstance } from 'i18next';
import { afterEach, expect, it } from 'vitest';
import { setBlockLocale } from './blocks/format';
import { interpolation, textNumbers } from './text-numbers';

afterEach(() => setBlockLocale('pt-BR'));

it('writes the numbers of a text as the reader does, and leaves texts and names alone', async () => {
  const i18n = createInstance();
  await i18n.use(textNumbers).init({
    lng: 'pt-BR',
    interpolation,
    resources: {
      'pt-BR': {
        translation: {
          rows_one: '{{count}} linha em {{table}}',
          rows_other: '{{count}} linhas em {{table}}',
          at: 'Versão {{version}}, linha {{line}}',
        },
      },
    },
  });
  const say = (count: number) => i18n.t('rows', { count, table: 'orders_2026 <b>' });

  setBlockLocale('pt-BR');
  expect(say(29421)).toBe('29.421 linhas em orders_2026 <b>');
  expect(say(1)).toBe('1 linha em orders_2026 <b>');
  expect(i18n.t('at', { version: 1024, line: 2048 })).toBe('Versão 1024, linha 2048');
  setBlockLocale('en');
  expect(say(29421)).toBe('29,421 linhas em orders_2026 <b>');
});
