/** Writes one text of a document, where it is. What is typed is already in the draft. */
import { Bold, Hash, Heading2, Heading3, Italic, Link, List, Quote } from 'lucide-react';
import { type ReactNode, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { MAX_PASSAGE_LENGTH, TEXT_TONES } from '../lib/layout';
import type { DashboardFilterDef, TextItem, TextTone } from '../types';

interface Props {
  item: TextItem;
  filterDefs: DashboardFilterDef[];
  onChange: (patch: Partial<Pick<TextItem, 'text' | 'variant' | 'tone'>>) => void;
  onNumber: (insert: (text: string) => void) => void;
  onDone: () => void;
}

/** Each one puts signs around what is selected, or begins its lines with one. */
const TOOLS: Array<{ name: string; icon: ReactNode; around?: [string, string]; sign?: string }> = [
  { name: 'heading', icon: <Heading2 />, sign: '## ' },
  { name: 'subheading', icon: <Heading3 />, sign: '### ' },
  { name: 'bold', icon: <Bold />, around: ['**', '**'] },
  { name: 'italic', icon: <Italic />, around: ['*', '*'] },
  { name: 'list', icon: <List />, sign: '- ' },
  { name: 'quote', icon: <Quote />, sign: '> ' },
  { name: 'link', icon: <Link />, around: ['[', '](https://)'] },
];

const VARIANTS = ['text', 'heading', 'callout'] as const;
const select =
  'h-8 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function PassageEditor({ item, filterDefs, onChange, onNumber, onDone }: Props) {
  const { t } = useTranslation('documents');
  const { t: tDash } = useTranslation('dash');
  const area = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const box = area.current;
    box?.focus();
    box?.setSelectionRange(box.value.length, box.value.length);
  }, []);

  /** Puts something around what is selected, or where the cursor is, and leaves it selected. */
  const wrap = (before: string, after = '') => {
    const box = area.current;
    if (!box) return;
    const { selectionStart: from, selectionEnd: to, value } = box;
    const text = value.slice(0, from) + before + value.slice(from, to) + after + value.slice(to);
    if (text.length > MAX_PASSAGE_LENGTH) return;
    onChange({ text });
    // When the new text is there.
    requestAnimationFrame(() => {
      box.focus();
      box.setSelectionRange(from + before.length, to + before.length);
    });
  };
  /** Begins the lines that are selected with a sign. */
  const begin = (sign: string) => {
    const box = area.current;
    if (!box) return;
    const from = box.value.lastIndexOf('\n', box.selectionStart - 1) + 1;
    const lines = box.value.slice(from, box.selectionEnd).split('\n');
    const text =
      box.value.slice(0, from) +
      lines.map((line) => sign + line.replace(/^(#{1,6}|-|>)\s+/, '')).join('\n') +
      box.value.slice(box.selectionEnd);
    if (text.length <= MAX_PASSAGE_LENGTH) onChange({ text });
    box.focus();
  };

  return (
    <div className="rounded-lg border border-primary bg-card shadow-sm">
      <div
        role="toolbar"
        aria-label={t('tools.label')}
        className="flex flex-wrap items-center gap-1 border-b p-1.5"
      >
        {TOOLS.map(({ name, icon, around, sign = '' }) => (
          <Button
            key={name}
            variant="ghost"
            size="icon"
            className="h-8 w-8 [&_svg]:h-4 [&_svg]:w-4"
            title={t(`tools.${name}`)}
            aria-label={t(`tools.${name}`)}
            onClick={() => (around ? wrap(...around) : begin(sign))}
          >
            {icon}
          </Button>
        ))}
        <Button
          variant="outline"
          size="sm"
          className="h-8"
          onClick={() => onNumber((text) => wrap(text))}
        >
          <Hash aria-hidden className="h-3.5 w-3.5" /> {t('number.action')}
        </Button>
        {filterDefs.length > 0 && (
          <select
            className={select}
            aria-label={tDash('text.insertFilter')}
            title={tDash('text.insertFilterHint')}
            value=""
            onChange={(e) => wrap(`{{${e.target.value}}}`)}
          >
            <option value="">{tDash('text.insertFilter')}</option>
            {filterDefs.map((def) => (
              <option key={def.key} value={def.key}>
                {def.label}
              </option>
            ))}
          </select>
        )}
        <select
          className={select}
          aria-label={tDash('text.variantLabel')}
          value={item.variant}
          onChange={(e) => onChange({ variant: e.target.value as TextItem['variant'] })}
        >
          {VARIANTS.map((variant) => (
            <option key={variant} value={variant}>
              {tDash(`text.${variant}`)}
            </option>
          ))}
        </select>
        {item.variant === 'callout' && (
          <select
            className={select}
            aria-label={tDash('text.toneLabel')}
            value={item.tone ?? 'info'}
            onChange={(e) => onChange({ tone: e.target.value as TextTone })}
          >
            {TEXT_TONES.map((tone) => (
              <option key={tone} value={tone}>
                {tDash(`text.tone.${tone}`)}
              </option>
            ))}
          </select>
        )}
        <Button size="sm" className="ml-auto h-8" onClick={onDone}>
          {t('tools.done')}
        </Button>
      </div>
      <textarea
        ref={area}
        className="[field-sizing:content] block min-h-32 w-full resize-y rounded-b-lg bg-transparent p-3 text-base leading-7 focus-visible:outline-none"
        value={item.text}
        maxLength={MAX_PASSAGE_LENGTH}
        aria-label={tDash('text.editorLabel')}
        onChange={(e) => onChange({ text: e.target.value })}
        onKeyDown={(e) => {
          if (e.key === 'Escape' || (e.key === 'Enter' && (e.metaKey || e.ctrlKey))) onDone();
        }}
      />
    </div>
  );
}
