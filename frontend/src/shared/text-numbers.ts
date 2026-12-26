import type { FormatterModule } from 'i18next';
import { formatPlain } from './blocks/format';

/** The numbers inside of a text are written as the ones of the charts beside it. */
export const textNumbers: FormatterModule = {
  type: 'formatter',
  init: () => {},
  add: () => {},
  addCached: () => {},
  format: (value: unknown) => (typeof value === 'number' ? formatPlain(value) : value) as string,
};

/** For the ones of `textNumbers`. React already escapes the texts. */
export const interpolation = { escapeValue: false, alwaysFormat: true };
