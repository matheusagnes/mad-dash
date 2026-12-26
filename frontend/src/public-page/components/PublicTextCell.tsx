// A text card, which has no header, no actions and no data.
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Callout } from '@/shared/blocks/Callout';
import { fillAddress, fillWith, inCard } from '@/shared/filters/filters';
import { LinkCard } from '@/shared/layout/LinkCard';
import { PictureCard } from '@/shared/layout/PictureCard';
import { Markdown } from '@/shared/notes/Markdown';
import { namedCards } from '@/shared/own/data';
import { OwnCard } from '@/shared/own/OwnCard';
import { todayIn } from '@/shared/period/period';
import { usePublicStore } from '../store';
import type { PublicTextItem } from '../types';
import { PublicCardFilters } from './PublicFilterBar';

export function PublicTextCell({ item }: { item: PublicTextItem }) {
  const { i18n } = useTranslation();
  const dashboard = usePublicStore((s) => s.dashboard);
  const loadPicture = usePublicStore((s) => s.picture);
  const values = usePublicStore((s) => s.filterValues);
  const defs = dashboard?.filters ?? [];
  const fill = fillWith(defs, values, i18n, todayIn(dashboard?.timezone));
  const url = item.url && fillAddress(item.url, defs, values);
  const filters = inCard(defs, item.id).length > 0 && <PublicCardFilters at={item.id} />;

  if (item.variant === 'link') {
    const words = { title: fill(item.title ?? ''), text: fill(item.text) };
    return <LinkCard item={{ ...item, ...words, url }} />;
  }

  if (item.variant === 'html') return <OwnNote item={item} title={fill(item.title ?? '')} />;

  if (item.variant === 'image' && item.picture) {
    return (
      <PictureCard picture={item.picture} text={fill(item.text)} load={loadPicture} url={url} />
    );
  }

  if (item.variant === 'callout') {
    return (
      <div className="ecell etext etext-callout">
        <Callout
          block={{
            type: 'callout',
            intent: item.tone ?? 'info',
            title: item.title && fill(item.title),
            text: '',
          }}
        >
          <Markdown text={item.text} fill={fill} />
          {filters}
        </Callout>
      </div>
    );
  }

  return (
    <div className={'ecell etext' + (item.variant === 'heading' ? ' etext-heading' : '')}>
      <div className="etext-body">
        <Markdown text={item.text} fill={fill} />
      </div>
      {filters}
    </div>
  );
}

function OwnNote({ item, title }: { item: PublicTextItem; title: string }) {
  const cells = usePublicStore((s) => s.cells);
  const filters = usePublicStore((s) => s.filterValues);
  const applyFilters = usePublicStore((s) => s.applyFilters);
  const cards = useMemo(
    () => namedCards(item.cards, (widget) => cells[widget]?.block),
    [item.cards, cells],
  );
  return (
    <div className="ecell etext">
      <OwnCard
        item={{ ...item, title }}
        cards={cards}
        filters={filters}
        onFilter={(key, value) => applyFilters({ [key]: value })}
      />
    </div>
  );
}
