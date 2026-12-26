import type { LiveChoice } from '../types';

/** What the server is asked for a live card, as a query. */
export function askLive({ quotes, city }: LiveChoice): string {
  return new URLSearchParams(city ? { city } : { quotes: (quotes ?? []).join(',') }).toString();
}

/** The two first digits of the number of a municipality are its state, at IBGE. */
const CODES: Record<string, string> = {
  11: 'RO',
  12: 'AC',
  13: 'AM',
  14: 'RR',
  15: 'PA',
  16: 'AP',
  17: 'TO',
  21: 'MA',
  22: 'PI',
  23: 'CE',
  24: 'RN',
  25: 'PB',
  26: 'PE',
  27: 'AL',
  28: 'SE',
  29: 'BA',
  31: 'MG',
  32: 'ES',
  33: 'RJ',
  35: 'SP',
  41: 'PR',
  42: 'SC',
  43: 'RS',
  50: 'MS',
  51: 'MT',
  52: 'GO',
  53: 'DF',
};

export const stateOf = (city: string): string => CODES[city.slice(0, 2)] ?? '';
