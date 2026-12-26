/** A card that is only the code of its author: a page of its own inside of the dashboard. */
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { FilterValues } from '../filters/filters';
import { type OwnData, OwnFrame } from './OwnFrame';

interface Props {
  item: { html?: string; title?: string; closed?: boolean };
  cards: Record<string, OwnData | null>;
  filters: FilterValues;
  onFilter: (key: string, value: string) => void;
}

export function OwnCard({ item, cards, filters, onFilter }: Props) {
  const { t } = useTranslation('own');
  const state = useMemo(() => ({ cards, filters }), [cards, filters]);
  if (item.closed || !item.html) return <p className="own-stopped">{t('waiting')}</p>;
  return (
    <OwnFrame
      code={item.html}
      title={item.title || t('card')}
      state={state}
      onFilter={(key, value) => {
        if ((filters[key] ?? '') !== value) onFilter(key, value);
      }}
    />
  );
}
