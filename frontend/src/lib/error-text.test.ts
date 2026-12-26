import { readFileSync } from 'node:fs';
import { afterAll, expect, it } from 'vitest';
import i18n, { SUPPORTED_LOCALES } from '@/app/i18n';
import { errorText } from './error-text';
import { ApiError } from './http';

afterAll(() => i18n.changeLanguage('pt-BR'));

const codes = [
  ...readFileSync('../backend/api/codes.go', 'utf8').matchAll(
    /^\t\w+ += "([a-z_.]+)"(?: +\/\/.*)?$/gm,
  ),
].map(([, code]) => code!);

it('has words in every language for all that the server refuses', async () => {
  expect(codes.length).toBeGreaterThan(80);
  for (const locale of SUPPORTED_LOCALES) {
    await i18n.changeLanguage(locale);
    const mute = codes.filter((code) => !i18n.exists(`errors:${code}`));
    expect(mute, locale).toEqual([]);
  }
});

it('never says the message of the server', async () => {
  await i18n.changeLanguage('pt-BR');
  const refused = new ApiError(422, 'params.invalid', 'Param "account" is required.');
  expect(errorText(refused)).toMatch(/^Um dos valores/);
  expect(errorText(new ApiError(400, 'some.new_code', 'In English'), 'Não deu')).toBe('Não deu');
  expect(errorText(new Error('Failed to fetch'))).toBe('Algo deu errado. Tente novamente.');
});
