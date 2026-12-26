/** A number made with the ones of other cards, each as the reader sees it. */
import { Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormulaEditor } from '@/features/formulas/FormulaEditor';
import type { FormulaName } from '@/features/formulas/api';
import { Button } from '@/shared/ui/button';
import { useBuilderStore } from '../../builder-store';
import type { ShownColumn } from '../../lib/shown-columns';
import { useWidget } from '../../queries';
import type { Mix } from '../../types';
import { Section, TextField } from './fields';
import { CardPicker } from './GuideFields';

/** engine/widget: how many cards a number may be made with. */
const MOST = 10;

const nameFor = (text: string, taken: string[]) => {
  const plain =
    text
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^_+|_+$/g, '')
      .slice(0, 50) || 'card';
  const first = /^\d/.test(plain) ? `card_${plain}` : plain;
  let name = first;
  for (let n = 2; taken.includes(name); n++) name = `${first}_${n}`;
  return name;
};

const isIn = (name: string, formula: string) => new RegExp(`\\b${name}\\b`).test(formula);

function Chosen({
  name,
  ulid,
  isUnused,
  onRemove,
}: {
  name: string;
  ulid: string;
  isUnused: boolean;
  onRemove: () => void;
}) {
  const { t } = useTranslation('builder');
  const { data } = useWidget(ulid);
  const label = data?.name ?? t('mix.unknown');
  return (
    <li className="flex items-center justify-between gap-2 text-sm">
      <span className="min-w-0">
        <span className="block truncate">{label}</span>
        <code className="block truncate text-xs text-muted-foreground">{name}</code>
        {isUnused && (
          <span className="block text-xs text-destructive">{t('mix.unused', { name })}</span>
        )}
      </span>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="h-7 w-7 shrink-0"
        aria-label={t('mix.remove', { name: label })}
        title={t('mix.remove', { name: label })}
        onClick={onRemove}
      >
        <Trash2 aria-hidden className="h-4 w-4" />
      </Button>
    </li>
  );
}

export function MixEditor({ columns }: { columns: ShownColumn[] }) {
  const { t } = useTranslation('builder');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const endCoalesce = useBuilderStore((s) => s.endCoalesce);
  const saved = useBuilderStore((s) => s.draft.display.style.mix);
  // What the server would refuse stays here until it is whole.
  const [draft, setDraft] = useState<Mix | undefined>(saved);
  const [written, setWritten] = useState(saved);
  if (saved !== written) {
    setWritten(saved); // somebody undid it, or opened another card
    setDraft(saved);
  }

  const numbers = columns.filter((column) => column.isNumber);
  const cards = Object.entries(draft?.cards ?? {});
  const names: FormulaName[] = [
    ...numbers.map(({ name, label }) => ({ name, label, type: 'number' as const, metric: true })),
    ...cards.map(([name]) => ({ name, label: name, type: 'number' as const, metric: true })),
  ];
  const change = (next: Mix | undefined, coalesce?: string) => {
    setDraft(next);
    const isWhole =
      next === undefined ||
      (next.formula.trim() !== '' &&
        Object.keys(next.cards).every((name) => isIn(name, next.formula)));
    if (!isWhole) return;
    setWritten(next);
    patchStyle({ mix: next, ...(next ? { goals: undefined } : {}) }, coalesce);
  };

  return (
    <Section title={t('mix.title')} isUsed={saved !== undefined}>
      <p className="text-xs text-muted-foreground">{t('mix.hint')}</p>
      {cards.length > 0 && (
        <ul className="flex flex-col gap-2">
          {cards.map(([name, ulid]) => (
            <Chosen
              key={name}
              name={name}
              ulid={ulid}
              isUnused={!isIn(name, draft?.formula ?? '')}
              onRemove={() => {
                const rest = Object.fromEntries(cards.filter(([other]) => other !== name));
                change(
                  draft && Object.keys(rest).length
                    ? { ...draft, cards: rest, formula: without(draft.formula, name) }
                    : undefined,
                );
              }}
            />
          ))}
        </ul>
      )}
      {draft && (
        <>
          <FormulaEditor
            label={t('mix.formula')}
            kind="metric"
            names={names}
            value={draft.formula}
            onChange={(formula) => change({ ...draft, formula }, 'mix.formula')}
          />
          <TextField
            label={t('mix.label')}
            maxLength={60}
            value={draft.label}
            onChange={(label) => change({ ...draft, label }, 'mix.label')}
            onBlur={endCoalesce}
          />
        </>
      )}
      {cards.length < MOST ? (
        <CardPicker
          key={cards.length}
          onChange={(ulid, called) => {
            const own = numbers.map(({ name }) => name);
            const name = nameFor(called, [...own, ...Object.keys(draft?.cards ?? {})]);
            change({
              ...draft,
              cards: { ...draft?.cards, [name]: ulid },
              formula: [draft?.formula ?? own[0], name].filter(Boolean).join(' + '),
            });
          }}
        />
      ) : (
        <p className="text-xs text-muted-foreground">{t('mix.most')}</p>
      )}
    </Section>
  );
}

/** Takes out what was added when the card was chosen. Anything else is for the author to fix. */
const without = (formula: string, name: string) =>
  formula.replace(new RegExp(`\\s*\\+\\s*${name}\\b|^${name}\\b\\s*\\+\\s*`), '');
