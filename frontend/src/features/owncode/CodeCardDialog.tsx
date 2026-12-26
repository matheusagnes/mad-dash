/** A card that is only code, and the cards of the dashboard whose rows it may see. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useEditorStore } from '@/features/dashboards/editor-store';
import { useWidgetsOf } from '@/features/dashboards/queries';
import type { DashboardFilterDef, LayoutItem, TextItem } from '@/features/dashboards/types';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { CARD_EXAMPLE } from './examples';
import { useNamedCards } from './named-cards';
import { OwnCodeDialog } from './OwnCodeDialog';

export type CodeFields = Pick<TextItem, 'title' | 'html' | 'cards'>;

const MAX_CARDS = 20;
/** The same as in the server. */
const NAME = /^[A-Za-z0-9_-]{1,64}$/;

interface Props {
  item?: TextItem;
  items: LayoutItem[];
  filterDefs: DashboardFilterDef[];
  dashUlid: string;
  onSave: (fields: CodeFields) => void;
  onClose: () => void;
}

export function CodeCardDialog({ item, items, filterDefs, dashUlid, onSave, onClose }: Props) {
  const { t } = useTranslation('owncode');
  const id = useId();
  const [title, setTitle] = useState(item?.title ?? '');
  const [chosen, setChosen] = useState(() =>
    Object.entries(item?.cards ?? {}).map(([name, widget]) => ({ name, widget })),
  );
  const widgets = useWidgetsOf(
    items.map(({ widget }) => widget),
    true,
  );
  const nameOf = (ulid: string) => widgets.data?.find((one) => one.ulid === ulid)?.name ?? ulid;
  const filters = useEditorStore((s) => s.filterValues);
  const isRight = (name: string, at: number) =>
    NAME.test(name) && chosen.findIndex((one) => one.name === name) === at;
  const named = Object.fromEntries(
    chosen.filter(({ name }, at) => isRight(name, at)).map(({ name, widget }) => [name, widget]),
  );
  const cards = useNamedCards(named, items, filterDefs, filters, dashUlid, true);
  const change = (at: number, change: Partial<{ name: string; widget: string }>) =>
    setChosen(chosen.map((one, i) => (i === at ? { ...one, ...change } : one)));

  return (
    <OwnCodeDialog
      title={t('card.title')}
      code={item?.html ?? ''}
      example={CARD_EXAMPLE}
      state={{ cards, filters }}
      canSave={title.trim() !== '' && chosen.every(({ name }, at) => isRight(name, at))}
      onSave={(html) => onSave({ title: title.trim(), html, cards: named })}
      onClose={onClose}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-title`}>{t('card.name')}</Label>
        <Input
          id={`${id}-title`}
          value={title}
          maxLength={120}
          onChange={(event) => setTitle(event.target.value)}
        />
        <p className="text-xs text-muted-foreground">{t('card.nameHint')}</p>
      </div>
      <fieldset className="flex flex-col gap-2">
        <legend className="text-sm font-medium">{t('card.cards')}</legend>
        <p className="text-xs text-muted-foreground">{t('card.cardsHint')}</p>
        {chosen.map((one, at) => (
          <div key={at} className="flex flex-wrap items-center gap-2">
            <Input
              className="w-40"
              aria-label={t('card.short')}
              aria-invalid={!isRight(one.name, at)}
              value={one.name}
              onChange={(event) => change(at, { name: event.target.value })}
            />
            <select
              className="h-9 min-w-0 flex-1 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              aria-label={t('card.card')}
              value={one.widget}
              onChange={(event) => change(at, { widget: event.target.value })}
            >
              {items.map(({ widget }) => (
                <option key={widget} value={widget}>
                  {nameOf(widget)}
                </option>
              ))}
            </select>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setChosen(chosen.filter((_, i) => i !== at))}
            >
              {t('card.remove')}
            </Button>
          </div>
        ))}
        {chosen.some(({ name }, at) => !isRight(name, at)) && (
          <p role="alert" className="text-sm text-destructive">
            {t('card.wrongName')}
          </p>
        )}
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="self-start"
          disabled={items.length === 0 || chosen.length >= MAX_CARDS}
          onClick={() =>
            setChosen([...chosen, { name: `card${chosen.length + 1}`, widget: items[0].widget }])
          }
        >
          {t('card.add')}
        </Button>
      </fieldset>
    </OwnCodeDialog>
  );
}
