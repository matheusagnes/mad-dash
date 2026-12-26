import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { resources } from '.';

const texts = (value: unknown, at = ''): [string, string][] =>
  typeof value === 'string'
    ? [[at, value]]
    : Object.entries(value as object).flatMap(([key, inner]) => texts(inner, `${at}.${key}`));

// "Analysis" is its name on the screen. "Widget" is only for who reads the API.
it('never says "widget" to people', () => {
  const said = texts(resources).filter(([, text]) =>
    /widget/i.test(text.replace(/\{\{.*?\}\}/g, '')),
  );
  expect(said).toEqual([]);
  for (const locale of ['pt_BR', 'es', 'fr']) {
    // The key of a text is the text in English.
    const mails = readFileSync(`../backend/lang/${locale}.json`, 'utf8');
    expect(mails.replaceAll(':widget', '').match(/.*widget.*/gi), locale).toBeNull();
  }
  for (const page of ['embed', 'public-page']) {
    const source = readFileSync(`src/${page}/i18n.ts`, 'utf8');
    expect(source.match(/'[^'\n]*\bwidgets?\b[^'\n]*'/gi), page).toBeNull();
  }
});
