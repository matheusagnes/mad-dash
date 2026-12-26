/**
 * How an organization writes dates and numbers, whatever the language of who reads, and where
 * its weeks begin. It is a value of the module, as the language of the blocks is, and for the
 * same reasons. The server has the same choices in backend/engine/locale/formats.go.
 */
export const DATE_FORMATS = ['dmy', 'mdy', 'ymd', 'dmy-dots'] as const;
export const NUMBER_FORMATS = ['comma', 'point', 'space'] as const;

export interface Formats {
  /** From 0 for Sunday to 6 for Saturday. Without it they begin on Monday. */
  firstWeekday?: number;
  dates?: (typeof DATE_FORMATS)[number];
  /** What is between the thousands. */
  numbers?: (typeof NUMBER_FORMATS)[number];
}

let chosen: Formats = {};

export function setFormats(next: Formats | null | undefined): void {
  chosen = next ?? {};
}

/** The day that weeks begin on, as `Date.getUTCDay` gives it. */
export const firstWeekday = (): number => chosen.firstWeekday ?? 1;

const SEPARATORS = { comma: [',', '.'], point: ['.', ','], space: ['\u00a0', ','] } as const;

/**
 * A number that was written for a language, with the separators that were chosen. `decimal` is
 * the mark of that language. The letters and the signs around the number stay.
 */
export function separated(text: string, decimal: string): string {
  if (!chosen.numbers) return text;
  const [group, mark] = SEPARATORS[chosen.numbers];
  return text.replace(/\d(?:[.,\u00a0\u202f'’]?\d)*/g, (number) => {
    const at = number.lastIndexOf(decimal);
    const integer = (at < 0 ? number : number.slice(0, at)).replace(/\D/g, '');
    const grouped = integer.replace(/\B(?=(\d{3})+(?!\d))/g, group);
    return at < 0 ? grouped : `${grouped}${mark}${number.slice(at + 1)}`;
  });
}

/** 2026-12-31 as it was chosen, or null to follow the language. */
export function numericDate(year: string, month: string, day: string): string | null {
  switch (chosen.dates) {
    case 'dmy':
      return `${day}/${month}/${year}`;
    case 'mdy':
      return `${month}/${day}/${year}`;
    case 'ymd':
      return `${year}-${month}-${day}`;
    case 'dmy-dots':
      return `${day}.${month}.${year}`;
    default:
      return null;
  }
}
