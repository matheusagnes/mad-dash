// One read-only markdown card. No header, no actions, no data — a text card
// on a public page is nothing but prose, rendered by this entry's own tiny
// markdown renderer (lib/markdown), which never interprets raw HTML and only
// links http(s) targets.
//
// variant 'callout' draws the shared block banner instead, with the rendered
// markdown passed as children.
import { useTranslation } from 'react-i18next';
import { Callout } from '@/shared/blocks/Callout';
import { fillWith } from '@/shared/filters/filters';
import { LinkCard } from '@/shared/layout/LinkCard';
import { PictureCard } from '@/shared/layout/PictureCard';
import { renderMarkdown } from '../lib/markdown';
import { usePublicStore } from '../store';
import type { PublicTextItem } from '../types';

export function PublicTextCell({ item }: { item: PublicTextItem }) {
  const { i18n } = useTranslation();
  const dashboard = usePublicStore((s) => s.dashboard);
  const loadPicture = usePublicStore((s) => s.picture);
  const values = usePublicStore((s) => s.filterValues);
  const fill = fillWith(dashboard?.filters ?? [], values, i18n, dashboard?.timezone);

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
          {renderMarkdown(item.text, fill)}
        </Callout>
      </div>
    );
  }

  return (
    <div className={'ecell etext' + (item.variant === 'heading' ? ' etext-heading' : '')}>
      <div className="etext-body">{renderMarkdown(item.text, fill)}</div>
    </div>
  );
}
