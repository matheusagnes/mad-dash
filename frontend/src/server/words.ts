/** What a dashboard on a page says besides its cards: the filters in effect and the texts. */
import type { i18n as I18n } from 'i18next';
import { mix } from '@/shared/blocks/color';
import { resolveTheme } from '@/shared/blocks/echarts/theme';
import type { Tone } from '@/shared/blocks/types';
import { defaultValueOf, type FilterLike, fillWith, sayFilter } from '@/shared/filters/filters';
import { addFilterTexts } from '@/shared/filters/texts';
import { type Paragraph, readMarkdown } from '@/shared/notes/read';
import { addPeriodTexts } from '@/shared/period/texts';

export interface AskedWords {
  locale: string;
  /** The day it is for the organization. */
  today: string;
  filters: FilterLike[];
  /** The values that somebody chose, by the key of the filter. */
  values: Record<string, unknown>;
  texts: Array<{ title?: string; text: string; tone?: Tone | 'info' }>;
}

export interface BoardWords {
  filters: Array<{ label: string; value: string }>;
  /** The color and the ground are the ones of its tone. */
  texts: Array<{ title: string; paragraphs: Paragraph[]; color: string; fill: string }>;
}

/** The little of i18next that these words need. */
function wordsIn(language: string): I18n {
  const known: Record<string, Record<string, string>> = {};
  const i18n = {
    language,
    addResourceBundle: (of: string, ns: string, texts: Record<string, string>) => {
      if (of === language) known[ns] = texts;
    },
    t: (key: string, { ns, ...values }: { ns: string; count?: number }) => {
      const plural = `${key}_${values.count === 1 ? 'one' : 'other'}`;
      const text = known[ns][values.count === undefined ? key : plural] ?? key;
      return text.replace(/\{\{(\w+)\}\}/g, (_, name: string) =>
        String((values as Record<string, unknown>)[name]),
      );
    },
  } as unknown as I18n;
  addFilterTexts(i18n);
  addPeriodTexts(i18n);
  return i18n;
}

export function boardWords({ locale, today, filters, values, texts }: AskedWords): BoardWords {
  const i18n = wordsIn(locale);
  const chosen = Object.fromEntries(
    filters.flatMap((def) =>
      values[def.key] === undefined || values[def.key] === null
        ? []
        : [[def.key, defaultValueOf({ ...def, default: values[def.key] as string })]],
    ),
  );
  const fill = fillWith(filters, chosen, i18n, today);
  return {
    filters: filters.flatMap((def) => {
      const value = chosen[def.key] ?? defaultValueOf(def);
      if (value === '' || value === '..') return [];
      return [{ label: def.label, value: sayFilter(def, value, i18n, today, { withDates: true }) }];
    }),
    texts: texts.map(({ title = '', text, tone }) => {
      const theme = resolveTheme();
      const color = !tone || tone === 'info' ? theme.palette[0] : theme.tones[tone];
      return {
        title: fill(title),
        paragraphs: readMarkdown(text, fill),
        color,
        fill: mix(color, '#ffffff', 0.08),
      };
    }),
  };
}
