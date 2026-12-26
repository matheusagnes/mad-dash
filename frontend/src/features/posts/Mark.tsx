import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import type { PlaceSummary, PostStatus } from './api';

const LETTERS: Record<string, string> = {
  instagram: 'Ig',
  facebook: 'Fb',
  threads: 'Th',
  tiktok: 'Tk',
  linkedin: 'In',
  youtube: 'Yt',
  pinterest: 'Pi',
  google_business: 'G',
};

export const TITLES: Record<string, string> = {
  instagram: 'Instagram',
  facebook: 'Facebook',
  threads: 'Threads',
  tiktok: 'TikTok',
  linkedin: 'LinkedIn',
  youtube: 'YouTube',
  pinterest: 'Pinterest',
  google_business: 'Google Business Profile',
};

export function NetworkMark({ network, className }: { network: string; className?: string }) {
  return (
    <span
      title={TITLES[network] ?? network}
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded border bg-background px-1 text-[10px] font-semibold leading-none text-foreground',
        className,
      )}
    >
      <span aria-hidden>{LETTERS[network] ?? network.slice(0, 2)}</span>
      <span className="sr-only">{TITLES[network] ?? network}</span>
    </span>
  );
}

type Shown = PostStatus | 'held';

/** What the dot says: a place that is held is scheduled, and does not go out at its time. */
export const shownStatus = (place: Pick<PlaceSummary, 'status' | 'held'>): Shown =>
  place.held ? 'held' : place.status;

export const shownStatusOf = (post: { status: PostStatus; places: PlaceSummary[] }): Shown =>
  post.status === 'scheduled' && post.places.some((place) => place.held) ? 'held' : post.status;

const DOTS: Record<Shown, string> = {
  draft: 'border border-muted-foreground',
  in_review: 'bg-amber-500',
  approved: 'bg-sky-600',
  scheduled: 'bg-primary',
  held: 'bg-amber-500 ring-2 ring-amber-500/30',
  publishing: 'bg-primary motion-safe:animate-pulse',
  published: 'bg-emerald-600',
  failed: 'bg-destructive',
  unknown: 'bg-destructive ring-2 ring-destructive/30',
};

/** The color is never alone: the name of the state is beside it, or read aloud. */
export function StatusDot({ status, isAlone }: { status: Shown; isAlone?: boolean }) {
  const { t } = useTranslation('posts');
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-xs">
      <span aria-hidden className={cn('h-2 w-2 shrink-0 rounded-full', DOTS[status])} />
      <span className={cn(isAlone && 'sr-only')}>{t(`statuses.${status}`)}</span>
    </span>
  );
}
