/** The numbers that the texts of a dashboard take from questions: {{revenue.s1.total}}. */
import type { AnyLayoutItem, FigureSeries, LayoutDoc, LayoutFigure, TextItem } from '../types';

const CITED = /\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\.[A-Za-z0-9_.]+\s*\}\}/g;

/** The marks of the numbers in a text, all together. */
export const citedIn = ({ title = '', text }: TextItem): string =>
  (`${title}\n${text}`.match(CITED) ?? []).join('');

/** A name for a question, that no other one of the dashboard has. */
export function figureKey(name: string, figures: LayoutFigure[]): string {
  const words = name
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 40);
  const first = /^[a-z]/.test(words) ? words : `n_${words}`.replace(/_$/, '');
  let key = first;
  for (let n = 2; figures.some((one) => one.key === key); n += 1) key = `${first}_${n}`;
  return key;
}

/** What a sentence that is ready asks for: "[total]", without the series, or "[s2.total]". */
const ASKED = /\[([a-z0-9.]+)\]/g;

export interface Sentence {
  /** With the marks, to go in the text. */
  text: string;
  /** With the numbers of now. */
  preview: string;
}

/** The ready sentences that a question has all the numbers for, about each of its series. */
export function sentencesOf(templates: string[], all: FigureSeries[], key: string): Sentence[] {
  const figures: Record<string, string> = Object.assign({}, ...all.map((one) => one.figures));
  return all.flatMap((series, i) =>
    templates.flatMap((template) => {
      const isOfMany = /\[s\d/.test(template);
      if (isOfMany && i > 0) return [];
      const nameOf = (asked: string) => (isOfMany ? asked : `${series.key}.${asked}`);
      const asked = [...template.matchAll(ASKED)].map(([, name]) => nameOf(name));
      if (asked.some((name) => figures[name] === undefined)) return [];
      return [
        {
          text: template.replace(ASKED, (_, name: string) => `{{${key}.${nameOf(name)}}}`),
          preview: template.replace(ASKED, (_, name: string) => figures[nameOf(name)]),
        },
      ];
    }),
  );
}

/** The items together with the questions that are only in the texts, as cards without a place. */
export function withCited({ items, figures = [] }: LayoutDoc): AnyLayoutItem[] {
  const placed = new Set(items.map((item) => (item.kind === 'text' ? '' : item.widget)));
  return [
    ...items,
    ...figures
      .filter(({ widget }) => !placed.has(widget))
      .map(({ widget, bindings }) => ({ widget, bindings, x: 0, y: 0, w: 1, h: 0 })),
  ];
}

/** Undoes withCited: what is left of the items, and the figures with the filters of each one. */
export function apartFromCited(
  all: AnyLayoutItem[],
  figures: LayoutFigure[] = [],
): Required<Pick<LayoutDoc, 'items' | 'figures'>> {
  return {
    items: all.filter((item) => item.h > 0),
    figures: figures.map((figure) => {
      const cited = all.find((item) => item.kind !== 'text' && item.widget === figure.widget);
      if (cited === undefined || cited.h > 0 || cited.kind === 'text') return figure;
      const { key, widget } = figure;
      return { key, widget, ...(cited.bindings ? { bindings: cited.bindings } : {}) };
    }),
  };
}
