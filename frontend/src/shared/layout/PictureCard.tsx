/** A picture in a dashboard, for the studio, an embed and a public link. */
import { useEffect, useState, type MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';

interface Props {
  picture: string;
  /** What is in it, for who cannot see it. */
  text: string;
  /** Brings the file, which only who sees the dashboard may have. It has to stay the same function. */
  load: (picture: string) => Promise<Blob>;
  /** An address outside, always https. */
  url?: string;
  /** Another dashboard, in the studio. */
  inside?: { href: string; open: () => void };
}

const HTTPS = /^https:\/\//i;

export function PictureCard({ picture, text, load, url, inside }: Props) {
  const { t } = useTranslation('filters');
  const [shown, setShown] = useState<{ picture: string; address: string | null }>();

  useEffect(() => {
    let isOver = false;
    let address: string | null = null;
    load(picture).then(
      (file) => {
        if (isOver) return;
        address = URL.createObjectURL(file);
        setShown({ picture, address });
      },
      () => !isOver && setShown({ picture, address: null }),
    );
    return () => {
      isOver = true;
      if (address !== null) URL.revokeObjectURL(address);
    };
  }, [picture, load]);

  const now = shown?.picture === picture ? shown : undefined;
  if (now === undefined) {
    return <div className="picc picc-empty" role="status" aria-label={t('pictureLoading')} />;
  }
  if (now.address === null) {
    return (
      <div className="picc picc-empty">
        <span>{text === '' ? t('pictureFailed') : text}</span>
      </div>
    );
  }
  const image = <img src={now.address} alt={text} draggable={false} />;
  const href = inside?.href ?? (url && HTTPS.test(url) ? url : undefined);
  if (href === undefined) return <div className="picc">{image}</div>;
  const onClick = (event: MouseEvent) => {
    if (!inside || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    inside.open();
  };
  return (
    <a
      className="picc"
      href={href}
      onClick={onClick}
      aria-label={text === '' ? t('pictureLink') : undefined}
      {...(inside ? {} : { target: '_blank', rel: 'noopener noreferrer' })}
    >
      {image}
      {!inside && text !== '' && <span className="lkc-aside">{t('newTab')}</span>}
    </a>
  );
}
