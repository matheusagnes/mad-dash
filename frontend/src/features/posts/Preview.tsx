import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import type { MediaFile, MediaRef } from './api';
import { Media } from './Media';

/** How much of the text each network shows before "more", about. */
const FOLDS: Record<string, number> = {
  instagram: 125,
  facebook: 480,
  tiktok: 100,
  linkedin: 210,
  youtube: 150,
  pinterest: 100,
  google_business: 200,
};
const TALL = new Set(['reel', 'story']);

/** About how a post looks in a network: the picture, the order of the words and where they are cut. */
export function Preview({
  network,
  kind,
  name,
  text,
  title,
  link,
  media,
  alts,
}: {
  network: string;
  kind: string;
  name: string;
  text: string;
  title: string;
  link: string;
  media: MediaFile[];
  alts: MediaRef[];
}) {
  const { t } = useTranslation('posts');
  const isTall = TALL.has(kind) || network === 'tiktok' || network === 'pinterest';
  const isWide = network === 'youtube';
  // These have the picture before the words.
  const isFirst = ['instagram', 'pinterest', 'youtube', 'google_business'].includes(network);
  const fold = FOLDS[network] ?? text.length;
  const letters = [...text];
  const isCut = letters.length > fold;
  const [first] = media;
  const picture = first && (
    <div className="relative">
      <Media
        file={first}
        alt={alts.find((one) => one.file === first.ulid)?.alt ?? ''}
        plays
        className={cn(
          'w-full',
          isTall ? 'aspect-[9/16]' : isWide ? 'aspect-video' : 'aspect-square',
        )}
      />
      {media.length > 1 && (
        <span className="absolute right-2 top-2 rounded-full bg-black/70 px-2 py-0.5 text-xs text-white">
          1/{media.length}
        </span>
      )}
    </div>
  );
  const words = kind !== 'story' && (title !== '' || text !== '') && (
    <div className="px-3 py-2 text-xs">
      {title !== '' && <p className="break-words font-semibold">{title}</p>}
      <p className="whitespace-pre-wrap break-words">
        {isCut ? letters.slice(0, fold).join('').trimEnd() : text}
        {isCut && <span className="text-muted-foreground"> … {t('seeMore')}</span>}
      </p>
      {link !== '' && <p className="mt-1 truncate text-muted-foreground">{link}</p>}
    </div>
  );
  return (
    <figure className="flex flex-col gap-1.5">
      <div className="overflow-hidden rounded-lg border bg-card">
        <p className="flex items-center gap-2 px-3 py-2 text-xs font-medium">
          <span aria-hidden className="h-6 w-6 shrink-0 rounded-full bg-muted" />
          <span className="truncate">{name}</span>
        </p>
        {isFirst && picture}
        {words}
        {!isFirst && picture}
        {!picture && !words && (
          <p className="px-3 pb-6 pt-3 text-center text-xs text-muted-foreground">
            {t('previewEmpty')}
          </p>
        )}
      </div>
      <figcaption className="text-xs text-muted-foreground">{t('previewHint')}</figcaption>
    </figure>
  );
}
