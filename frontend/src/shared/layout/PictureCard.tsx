/** A picture in a dashboard, for the studio, an embed and a public link. */
import { useEffect, useState, type MouseEvent, type ReactNode } from 'react';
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
  /** Numbers over the picture, which then is not a link. */
  children?: ReactNode;
}

const HTTPS = /^https:\/\//i;

/** The address of a picture here: undefined while it comes, and null when it did not. */
function usePicture(picture: string, load: Props['load']): string | null | undefined {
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

  return shown?.picture === picture ? shown.address : undefined;
}

/** A picture in the middle of a text. */
export function PictureInText({ picture, text, load }: Pick<Props, 'picture' | 'text' | 'load'>) {
  const { t } = useTranslation('filters');
  const address = usePicture(picture, load);
  if (address === undefined) return <p role="status">{t('pictureLoading')}</p>;
  if (address === null) return <p>{text === '' ? t('pictureFailed') : text}</p>;
  return <img className="note-picture" src={address} alt={text} />;
}

/** The picture with what goes over it, which follows it when the card changes size. */
function Spotted({ image, children }: { image: ReactNode; children: ReactNode }) {
  return (
    <div className="picc picc-spotted">
      <div className="picc-frame">
        {image}
        {children}
      </div>
    </div>
  );
}

export function PictureCard({ picture, text, load, url, inside, children }: Props) {
  const { t } = useTranslation('filters');
  const address = usePicture(picture, load);
  if (address === undefined) {
    return <div className="picc picc-empty" role="status" aria-label={t('pictureLoading')} />;
  }
  if (address === null) {
    return (
      <div className="picc picc-empty">
        <span>{text === '' ? t('pictureFailed') : text}</span>
      </div>
    );
  }
  const image = <img src={address} alt={text} draggable={false} />;
  const href = inside?.href ?? (url && HTTPS.test(url) ? url : undefined);
  if (children) return <Spotted image={image}>{children}</Spotted>;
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
