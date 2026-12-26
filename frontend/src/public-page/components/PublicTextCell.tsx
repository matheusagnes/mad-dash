// A text card, which has no header, no actions and no data.
import { useTranslation } from 'react-i18next';
import { Callout } from '@/shared/blocks/Callout';
import { fillWith } from '@/shared/filters/filters';
import { LinkCard } from '@/shared/layout/LinkCard';
import { LiveCard } from '@/shared/layout/LiveCard';
import { PictureCard } from '@/shared/layout/PictureCard';
import { SheetCard } from '@/shared/layout/SheetCard';
import { Markdown } from '@/shared/notes/Markdown';
import { todayIn } from '@/shared/period/period';
import { usePublicStore } from '../store';
import type { PublicTextItem } from '../types';

export function PublicTextCell({ item }: { item: PublicTextItem }) {
  const { i18n } = useTranslation();
  const dashboard = usePublicStore((s) => s.dashboard);
  const loadPicture = usePublicStore((s) => s.picture);
  const loadLive = usePublicStore((s) => s.live);
  const values = usePublicStore((s) => s.filterValues);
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

  if (item.variant === 'sheet' && item.block) {
    return (
      <div className="ecell">
        <div className="ecell-body cell-block">
          <SheetCard title={fill(item.title ?? '')} block={item.block} />
        </div>
      </div>
    );
  }

  if (item.variant === 'live') {
    return (
      <div className="ecell">
        <div className="ecell-body cell-block">
          <LiveCard title={fill(item.title ?? '')} ask={item.id} load={loadLive} />
        </div>
      </div>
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
