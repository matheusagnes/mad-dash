import type { MarkdownClasses } from '@/shared/notes/Markdown';

const HEADINGS = [
  'text-2xl font-bold',
  'text-xl font-bold',
  'text-lg font-semibold',
  'text-base font-semibold',
  'text-sm font-semibold',
  'text-sm font-medium',
];

const PASSAGE_HEADINGS = [
  'pt-2 text-3xl font-bold tracking-tight',
  'pt-2 text-2xl font-bold tracking-tight',
  'pt-1 text-lg font-semibold',
  'font-semibold',
  'text-sm font-semibold',
  'text-sm font-medium',
];

export const markdownClasses: MarkdownClasses = {
  code: 'rounded bg-muted px-1 py-px font-mono text-[0.85em]',
  link: 'text-primary underline underline-offset-2',
  rule: 'my-2 border-border',
  quote: 'border-l-2 border-border pl-2 text-muted-foreground',
  list: (isOrdered) => `ml-4 space-y-0.5 ${isOrdered ? 'list-decimal' : 'list-disc'}`,
  heading: (level) => HEADINGS[level - 1],
};

/** In a document, where the texts are the page itself. */
export const passageClasses: MarkdownClasses = {
  ...markdownClasses,
  rule: 'my-4 border-border',
  quote: 'border-l-2 border-primary pl-4 text-muted-foreground',
  list: (isOrdered) => `ml-6 space-y-1 ${isOrdered ? 'list-decimal' : 'list-disc'}`,
  heading: (level) => PASSAGE_HEADINGS[level - 1],
};
