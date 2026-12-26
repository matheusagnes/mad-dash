/** Sheets of labels that shops sell, by their measures, and rolls of label printers. */
import type { Labels } from '../api';

type Sheet = Pick<
  Labels,
  'paper' | 'columns' | 'rows' | 'width' | 'height' | 'top' | 'left' | 'gapX' | 'gapY'
>;

const sheet = (
  paper: Sheet['paper'],
  [columns, rows]: [number, number],
  [width, height]: [number, number],
  [top, left]: [number, number],
  [gapX, gapY]: [number, number],
): Sheet => ({ paper, columns, rows, width, height, top, left, gapX, gapY });

const roll = (width: number, height: number) =>
  sheet('roll', [1, 1], [width, height], [0, 0], [0, 0]);

export const SHEETS: Record<string, Sheet> = {
  a4_24: sheet('a4', [3, 8], [63.5, 33.9], [12.9, 7.2], [2.5, 0]),
  a4_14: sheet('a4', [2, 7], [99.1, 38.1], [15.1, 4.7], [2.5, 0]),
  a4_65: sheet('a4', [5, 13], [38.1, 21.2], [10.7, 4.7], [2.5, 0]),
  letter_30: sheet('letter', [3, 10], [66.7, 25.4], [12.7, 4.8], [3.2, 0]),
  letter_10: sheet('letter', [2, 5], [101.6, 50.8], [12.7, 4.1], [4.2, 0]),
  roll_50: roll(50, 30),
  roll_100: roll(100, 50),
};

/** Which of them the labels are, or `custom`. */
export const sheetOf = (labels: Labels) =>
  Object.entries(SHEETS).find(([, one]) =>
    (Object.keys(one) as (keyof Sheet)[]).every((key) => one[key] === labels[key]),
  )?.[0] ?? 'custom';

const PAPERS = { a4: [210, 297], letter: [215.9, 279.4] } as const;

/** Whether all the labels are inside of the page, as the server asks. */
export function fits({ paper, columns, rows, width, height, top, left, gapX, gapY }: Labels) {
  if (paper === 'roll') return true;
  const [across, down] = PAPERS[paper];
  return (
    left + columns * width + (columns - 1) * gapX <= across + 0.5 &&
    top + rows * height + (rows - 1) * gapY <= down + 0.5
  );
}

export const place = (field: string) => `{{${field}}}`;

/** The texts of the studio write a place as <<Name>>: the braces are for what goes in the text. */
export const withPlaces = (text: string) => text.replaceAll('<<', '{{').replaceAll('>>', '}}');

/** Labels to begin with: the first two fields of the table. */
export const newLabels = (fields: string[]): Labels => ({
  ...SHEETS.a4_24!,
  size: 9,
  center: false,
  border: false,
  lines: fields.slice(0, 2).map(place),
});
