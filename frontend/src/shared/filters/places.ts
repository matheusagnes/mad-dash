/** How the reader sees the places of a filter. What is chosen stays as it is in the data. */
export type Place = 'country' | 'state' | 'city' | 'postal';

const STATES: Record<string, string> = {
  AC: 'Acre',
  AL: 'Alagoas',
  AM: 'Amazonas',
  AP: 'Amapá',
  BA: 'Bahia',
  CE: 'Ceará',
  DF: 'Distrito Federal',
  ES: 'Espírito Santo',
  GO: 'Goiás',
  MA: 'Maranhão',
  MG: 'Minas Gerais',
  MS: 'Mato Grosso do Sul',
  MT: 'Mato Grosso',
  PA: 'Pará',
  PB: 'Paraíba',
  PE: 'Pernambuco',
  PI: 'Piauí',
  PR: 'Paraná',
  RJ: 'Rio de Janeiro',
  RN: 'Rio Grande do Norte',
  RO: 'Rondônia',
  RR: 'Roraima',
  RS: 'Rio Grande do Sul',
  SC: 'Santa Catarina',
  SE: 'Sergipe',
  SP: 'São Paulo',
  TO: 'Tocantins',
};

export function sayPlace(value: string, place: Place | undefined, language: string): string {
  const code = value.trim().toUpperCase();
  switch (place) {
    case 'state':
      return STATES[code] ?? value;
    case 'country':
      // What writes the PDF has no names of countries.
      if (!/^[A-Z]{2}$/.test(code) || typeof Intl.DisplayNames !== 'function') return value;
      return new Intl.DisplayNames([language], { type: 'region' }).of(code) ?? value;
    case 'postal':
      return /^\d{8}$/.test(code) ? `${code.slice(0, 5)}-${code.slice(5)}` : value;
    default:
      return value;
  }
}
