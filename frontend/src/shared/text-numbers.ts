import type { FormatterModule } from 'i18next';
import { formatPlain } from './blocks/format';

// These stand for something and count nothing: "version 1024", "line 2048".
const NAMES = ['version', 'value', 'row', 'line', 'col'];

/** The numbers inside of a text are written as the ones of the charts beside it. */
export const textNumbers: FormatterModule = {
  type: 'formatter',
  init: () => {},
  add: () => {},
  addCached: () => {},
  format: (value: unknown, _format, _lng, options) =>
    typeof value === 'number' && !NAMES.includes(options?.interpolationkey as string)
      ? formatPlain(value)
      : (value as string),
};

/** For the ones of `textNumbers`. React already escapes the texts. */
export const interpolation = { escapeValue: false, alwaysFormat: true };
