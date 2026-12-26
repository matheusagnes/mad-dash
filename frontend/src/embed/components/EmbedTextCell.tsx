// One read-only markdown card. No header, no actions, no data — a text card
// in the embed is nothing but prose, rendered by the embed's own tiny
// markdown renderer (lib/markdown).
//
// variant 'callout' draws the shared block banner instead, with the rendered
// markdown passed as children — same component the studio and the public page
// use, so an authored banner looks identical everywhere.
import { useTranslation } from 'react-i18next';
import { Callout } from '@/shared/blocks/Callout';
import { fillWith } from '@/shared/filters/filters';
import { LinkCard } from '@/shared/layout/LinkCard';
import { PictureCard } from '@/shared/layout/PictureCard';
import { renderMarkdown } from '../lib/markdown';
import { useEmbedStore } from '../store';
import type { EmbedTextItem } from '../types';

export function EmbedTextCell({ item }: { item: EmbedTextItem }) {
  const { i18n } = useTranslation();
  const dashboard = useEmbedStore((s) => s.dashboard);
  const loadPicture = useEmbedStore((s) => s.picture);
  const values = useEmbedStore((s) => s.filterValues);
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
