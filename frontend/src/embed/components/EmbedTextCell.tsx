// A text card, which has no header, no actions and no data.
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Callout } from '@/shared/blocks/Callout';
import { fillWith } from '@/shared/filters/filters';
import { LinkCard } from '@/shared/layout/LinkCard';
import { PictureCard } from '@/shared/layout/PictureCard';
import { Markdown } from '@/shared/notes/Markdown';
import { todayIn } from '@/shared/period/period';
import { ActionCard } from '@/shared/writes/ActionCard';
import { RecordsCard } from '@/shared/writes/RecordsCard';
import { whereOf } from '@/shared/writes/values';
import { useEmbedStore } from '../store';
import type { EmbedTextItem } from '../types';

export function EmbedTextCell({ item }: { item: EmbedTextItem }) {
  const { i18n } = useTranslation();
  const dashboard = useEmbedStore((s) => s.dashboard);
  const loadPicture = useEmbedStore((s) => s.picture);
  const values = useEmbedStore((s) => s.filterValues);
  const getWriter = useEmbedStore((s) => s.writer);
  const { limits } = item;
  const filters = dashboard?.filters;
  const where = useMemo(() => whereOf(limits, filters ?? [], values), [limits, filters, values]);
  const fill = fillWith(dashboard?.filters ?? [], values, i18n, todayIn(dashboard?.timezone));

  if (item.variant === 'link') {
    const words = { title: fill(item.title ?? ''), text: fill(item.text) };
    return <LinkCard item={{ ...item, ...words }} />;
  }

  if (item.variant === 'image' && item.picture) {
    return (
      <PictureCard
        picture={item.picture}
        text={fill(item.text)}
        load={loadPicture}
        url={item.url}
      />
    );
  }

  if (item.variant === 'action' || item.variant === 'records') {
    const writer = getWriter();
    if (!writer) return null;
    const same = {
      ulid: item.write ?? '',
      writer,
      where,
      title: fill(item.title ?? ''),
      closed: item.closed,
    };
    return item.variant === 'action' ? (
      <ActionCard {...same} text={fill(item.text)} />
    ) : (
      <RecordsCard {...same} />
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
        </Callout>
      </div>
    );
  }

  return (
    <div className={'ecell etext' + (item.variant === 'heading' ? ' etext-heading' : '')}>
      <div className="etext-body">
        <Markdown text={item.text} fill={fill} />
      </div>
    </div>
  );
}
