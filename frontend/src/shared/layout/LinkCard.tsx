/** A card that opens something, for the studio, an embed and a public link. */
import type { MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';

export interface LinkItem {
  title?: string;
  text: string;
  /** An address outside, always https. */
  url?: string;
  /** It opens something that the person may not see, and nothing else is told. */
  closed?: boolean;
}

interface Props {
  item: LinkItem;
  /** Another dashboard, in the studio. */
  inside?: { href: string; open: () => void };
  /** The page around it opens the address. */
  onLeave?: (url: string) => void;
}

const HTTPS = /^https:\/\//i;

export function LinkCard({ item, inside, onLeave }: Props) {
  const { t } = useTranslation('filters');
  const href = inside?.href ?? (item.url && HTTPS.test(item.url) ? item.url : undefined);
  if (item.closed || href === undefined) {
    return (
      <div className="lkc lkc-closed">
        <span className="lkc-words lkc-text">{t('linkClosed')}</span>
      </div>
    );
  }
  const onClick = (event: MouseEvent) => {
    if (!(inside || onLeave) || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      return;
    }
    event.preventDefault();
    if (inside) inside.open();
    else onLeave?.(href);
  };

  return (
    <a
      className="lkc"
      href={href}
      onClick={onClick}
      {...(inside ? {} : { target: '_blank', rel: 'noopener noreferrer' })}
    >
      <span className="lkc-words">
        <span className="lkc-title">{item.title}</span>
        {item.text !== '' && <span className="lkc-text">{item.text}</span>}
      </span>
      {!inside && <span className="lkc-aside">{t('newTab')}</span>}
      <svg viewBox="0 0 24 24" aria-hidden="true">
        {inside ? <path d="M5 12h14M13 6l6 6-6 6" /> : <path d="M7 17 17 7M8 7h9v9" />}
      </svg>
    </a>
  );
}
