import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import type { PostStatus } from './api';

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

const DOTS: Record<PostStatus, string> = {
  draft: 'border border-muted-foreground',
  in_review: 'bg-amber-500',
  approved: 'bg-sky-600',
  scheduled: 'bg-primary',
  publishing: 'bg-primary motion-safe:animate-pulse',
  published: 'bg-emerald-600',
  failed: 'bg-destructive',
  unknown: 'bg-destructive ring-2 ring-destructive/30',
};

/** The color is never alone: the name of the state is beside it, or read aloud. */
export function StatusDot({ status, isAlone }: { status: PostStatus; isAlone?: boolean }) {
  const { t } = useTranslation('posts');
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-xs">
      <span aria-hidden className={cn('h-2 w-2 shrink-0 rounded-full', DOTS[status])} />
      <span className={cn(isAlone && 'sr-only')}>{t(`statuses.${status}`)}</span>
    </span>
  );
}
