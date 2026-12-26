/** What a dashboard on a page says besides its cards: the filters in effect and the texts. */
import type { i18n as I18n } from 'i18next';
import { mix } from '@/shared/blocks/color';
import { resolveTheme } from '@/shared/blocks/echarts/theme';
import { separated } from '@/shared/formats';
import type { Tone } from '@/shared/blocks/types';
import {
  defaultValueOf,
  type Figures,
  type FilterLike,
  fillAddress,
  fillWith,
  sayFilter,
} from '@/shared/filters/filters';
import { addFilterTexts } from '@/shared/filters/texts';
import { type Paragraph, readMarkdown } from '@/shared/notes/read';
import { addPeriodTexts } from '@/shared/period/texts';
import { addTableTexts } from '@/shared/table/texts';

/** What somebody chose about a column of a table, or for a parameter, which has no op. */
export interface ChosenCondition {
  label: string;
  type: string;
  op: string;
  value: unknown;
}

export interface AskedWords {
  locale: string;
  /** The day it is for the organization. */
  today: string;
  filters: FilterLike[];
  /** The values that somebody chose, by the key of the filter. */
  values: Record<string, unknown>;
  texts: Array<{ title?: string; text: string; tone?: Tone | 'info'; url?: string }>;
  conditions?: ChosenCondition[];
  figures?: Figures;
}

export interface BoardWords {
  filters: Array<{ label: string; value: string }>;
  /** The color and the ground are the ones of its tone. */
  texts: Array<{
    title: string;
    paragraphs: Paragraph[];
    color: string;
    fill: string;
    url: string;
  }>;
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
  addTableTexts(i18n);
  return i18n;
}

function sayCondition({ type, op, value }: ChosenCondition, i18n: I18n, today: string): string {
  // All its digits: a condition is not rounded.
  const numbers = new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 15 });
  const mark = numbers.format(1.5).slice(1, 2);
  const one = (item: unknown): string => {
    if (typeof item === 'number') return separated(numbers.format(item), mark);
    const kind = type === 'date' || type === 'datetime' ? 'date_range' : type;
    return sayFilter({ key: '', label: '', type: kind }, String(item), i18n, today, {
      withDates: true,
    });
  };
  const values = value === null || value === undefined ? [] : [value].flat();
  const words = values.map(one).join(', ');
  return op === '' || op === '=' || op === 'in'
    ? words
    : `${i18n.t(`op.${op}`, { ns: 'table' })} ${words}`.trim();
}

export function boardWords({
  locale,
  today,
  filters,
  values,
  texts,
  conditions = [],
  figures = {},
}: AskedWords): BoardWords {
  const i18n = wordsIn(locale);
  const chosen = Object.fromEntries(
    filters.flatMap((def) =>
      values[def.key] === undefined || values[def.key] === null
        ? []
        : [[def.key, defaultValueOf({ ...def, default: values[def.key] as string })]],
    ),
  );
  const fill = fillWith(filters, chosen, i18n, today, figures);
  const ofBoard = filters.flatMap((def) => {
    const value = chosen[def.key] ?? defaultValueOf(def);
    if (value === '' || value === '..') return [];
    return [{ label: def.label, value: sayFilter(def, value, i18n, today, { withDates: true }) }];
  });
  const ofTable = conditions.map((it) => ({
    label: it.label,
    value: sayCondition(it, i18n, today),
  }));
  return {
    filters: [...ofBoard, ...ofTable],
    texts: texts.map(({ title = '', text, tone, url = '' }) => {
      const theme = resolveTheme();
      const color = !tone || tone === 'info' ? theme.palette[0] : theme.tones[tone];
      return {
        title: fill(title),
        paragraphs: readMarkdown(text, fill),
        url: fillAddress(url, filters, chosen),
        color,
        fill: mix(color, '#ffffff', 0.08),
      };
    }),
  };
}
