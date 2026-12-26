import { useTranslation } from 'react-i18next';
import { Label } from '@/shared/ui/label';

interface Props {
  id: string;
  cards: Array<{ ulid: string; name: string }>;
  /** Null is the whole dashboard. */
  value: string | null;
  onChange: (value: string | null) => void;
  /** Cards that already have something, to say so beside the name. */
  marked?: Set<string | null>;
}

/** What somebody outside gets to see: the whole dashboard or one of its published cards. */
export function CardChoice({ id, cards, value, onChange, marked }: Props) {
  const { t } = useTranslation('dash');
  const named = (name: string, card: string | null) =>
    marked?.has(card) ? t('cardChoice.marked', { name }) : name;
  const isGone = value !== null && !cards.some((card) => card.ulid === value);
  const gone = [...(marked ?? [])].filter(
    (card): card is string => card !== null && !cards.some((one) => one.ulid === card),
  );
  return (
    <div className="space-y-1">
      <Label htmlFor={id} className="text-xs">
        {t('cardChoice.label')}
      </Label>
      <select
        id={id}
        className="h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        value={value ?? ''}
        onChange={(event) => onChange(event.target.value || null)}
      >
        <option value="">{named(t('cardChoice.whole'), null)}</option>
        {cards.map((card) => (
          <option key={card.ulid} value={card.ulid}>
            {named(card.name, card.ulid)}
          </option>
        ))}
        {(isGone ? [...new Set([value, ...gone])] : gone).map((card) => (
          <option key={card} value={card}>
            {t('cardChoice.gone')}
          </option>
        ))}
      </select>
    </div>
  );
}
