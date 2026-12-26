import { Check, Copy, Pencil, Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { useCopy } from '@/lib/clipboard';
import { errorText } from '@/lib/error-text';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  type PostLink,
  type PostSummary,
  useEndPostLink,
  usePostLinks,
  useSavePostLink,
} from './api';
import { choose } from './styles';
import { addDays, sayDay, sayMoment, wallOf } from './zone';

/** How long a new link works, unless somebody chooses another day. */
const USUAL_DAYS = 30;
const SHORTEST_PASSWORD = 6;
const OUT = new Set(['publishing', 'published', 'unknown']);
const ownerOf = (post: PostSummary) => post.customer?.ulid ?? '';

/** The addresses where customers review posts, and a new one for the posts that are on the screen. */
export function LinksDialog({
  posts,
  zone,
  only,
  onClose,
}: {
  posts: PostSummary[];
  zone: string;
  /** Only the links that have this post. */
  only?: string;
  onClose: () => void;
}) {
  const { t } = useTranslation('posts');
  const all = usePostLinks();
  const [editing, setEditing] = useState<PostLink | 'new' | null>(null);
  const [ending, setEnding] = useState<PostLink | null>(null);
  const end = useEndPostLink();
  const links = all.data?.filter((one) => only === undefined || one.posts.includes(only));

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {editing === null || editing === 'new'
              ? t(editing ? 'links.new' : 'links.title')
              : t('links.editing', { name: editing.name })}
          </DialogTitle>
          <DialogDescription>{t('links.hint')}</DialogDescription>
        </DialogHeader>
        {editing !== null ? (
          <LinkForm
            link={editing === 'new' ? null : editing}
            posts={posts}
            zone={zone}
            onDone={() => setEditing(null)}
          />
        ) : (
          <>
            {all.isPending && <Skeleton className="h-24 w-full" />}
            {all.isError && <LoadFailed retry={() => void all.refetch()} />}
            {links?.length === 0 && (
              <p className="text-sm text-muted-foreground">{t('links.empty')}</p>
            )}
            {links !== undefined && links.length > 0 && (
              <ul className="divide-y divide-border rounded-lg border">
                {links.map((one) => (
                  <LinkRow
                    key={one.ulid}
                    link={one}
                    onEdit={() => setEditing(one)}
                    onEnd={() => setEnding(one)}
                  />
                ))}
              </ul>
            )}
            <Button className="self-start" onClick={() => setEditing('new')}>
              {t('links.new')}
            </Button>
          </>
        )}
        <AlertDialog open={ending !== null} onOpenChange={(open) => !open && setEnding(null)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t('links.endTitle')}</AlertDialogTitle>
              <AlertDialogDescription>{t('links.endHint')}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('links.cancel')}</AlertDialogCancel>
              <AlertDialogAction
                onClick={() =>
                  ending &&
                  end.mutate(ending.ulid, { onError: (error) => toast.error(errorText(error)) })
                }
              >
                {t('links.endYes')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </DialogContent>
    </Dialog>
  );
}

function LinkRow({
  link,
  onEdit,
  onEnd,
}: {
  link: PostLink;
  onEdit: () => void;
  onEnd: () => void;
}) {
  const { t, i18n } = useTranslation('posts');
  const { copied, copy } = useCopy();
  const { name } = link;
  const about = [
    link.customer?.name,
    t('links.count', { count: link.posts.length }),
    link.lastDay &&
      !link.ended &&
      t('links.until', { day: sayDay(link.lastDay, i18n.language, { dateStyle: 'short' }) }),
    link.hasPassword && t('links.locked'),
  ].filter(Boolean);

  return (
    <li className="flex flex-col gap-1.5 px-3 py-2.5 text-sm">
      <div className="flex items-center gap-1">
        <span className="min-w-0 flex-1">
          <span className="block break-words font-medium">{name}</span>
          <span className="block text-xs text-muted-foreground">
            {about.join(' · ')}
            {link.ended && (
              <span className="font-medium text-destructive"> · {t('links.ended')}</span>
            )}
          </span>
        </span>
        <Button
          size="icon"
          variant="ghost"
          aria-label={t('links.copy', { name })}
          onClick={() =>
            void copy(link.url).then((done) =>
              done ? toast.success(t('links.copied')) : toast.error(t('links.copyFailed')),
            )
          }
        >
          {copied ? (
            <Check aria-hidden className="h-4 w-4" />
          ) : (
            <Copy aria-hidden className="h-4 w-4" />
          )}
        </Button>
        <Button size="icon" variant="ghost" aria-label={t('links.edit', { name })} onClick={onEdit}>
          <Pencil aria-hidden className="h-4 w-4" />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t('links.end', { name })} onClick={onEnd}>
          <Trash2 aria-hidden className="h-4 w-4" />
        </Button>
      </div>
      {link.closed ? (
        <p className="text-xs font-medium text-destructive">{t('links.closed')}</p>
      ) : (
        <p className="select-all break-all text-xs text-muted-foreground">{link.url}</p>
      )}
    </li>
  );
}

function LinkForm({
  link,
  posts,
  zone,
  onDone,
}: {
  link: PostLink | null;
  posts: PostSummary[];
  zone: string;
  onDone: () => void;
}) {
  const { t, i18n } = useTranslation('posts');
  const save = useSavePostLink();
  const id = useId();
  const waiting = posts.filter(
    (one) => !OUT.has(one.status) || (link?.posts.includes(one.ulid) ?? false),
  );
  const owners = new Map(waiting.map((one) => [ownerOf(one), one.customer?.name ?? '']));
  const [owner, setOwner] = useState(
    link?.customer?.ulid ?? (link ? '' : ([...owners.keys()][0] ?? '')),
  );
  const candidates = waiting.filter((one) => ownerOf(one) === owner);
  const [left, setLeft] = useState<string[]>(
    link ? waiting.filter((one) => !link.posts.includes(one.ulid)).map((one) => one.ulid) : [],
  );
  const [name, setName] = useState(link?.name ?? t('links.usualName'));
  const [lastDay, setLastDay] = useState(
    link ? (link.lastDay ?? '') : addDays(wallOf(new Date(), zone).slice(0, 10), USUAL_DAYS),
  );
  const [password, setPassword] = useState('');
  const [isOpen, setIsOpen] = useState(false);
  const chosen = candidates.filter((one) => !left.includes(one.ulid)).map((one) => one.ulid);
  // One that became of another customer is on the screen too, and does not stay.
  const elsewhere = link?.posts.filter((ulid) => !posts.some((one) => one.ulid === ulid)) ?? [];
  const total = [...elsewhere, ...chosen];

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(
          {
            ulid: link?.ulid,
            name: name.trim(),
            posts: total,
            lastDay: lastDay || null,
            password: isOpen ? null : password || undefined,
          },
          { onSuccess: onDone },
        );
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>{t('links.name')}</Label>
        <Input
          id={`${id}-name`}
          required
          maxLength={120}
          value={name}
          aria-describedby={`${id}-name-hint`}
          onChange={(event) => setName(event.target.value)}
        />
        <p id={`${id}-name-hint`} className="text-xs text-muted-foreground">
          {t('links.nameHint')}
        </p>
      </div>
      {!link && owners.size > 1 && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-customer`}>{t('links.customer')}</Label>
          <select
            id={`${id}-customer`}
            className={choose}
            value={owner}
            onChange={(event) => setOwner(event.target.value)}
          >
            {[...owners].map(([ulid, says]) => (
              <option key={ulid} value={ulid}>
                {says || t('links.house')}
              </option>
            ))}
          </select>
        </div>
      )}
      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1 text-sm font-medium">{t('links.posts')}</legend>
        <p className="text-xs text-muted-foreground">{t('links.postsHint')}</p>
        {candidates.length === 0 && <p className="text-sm">{t('links.noPosts')}</p>}
        {candidates.length > 0 && (
          <ul className="max-h-52 divide-y divide-border overflow-y-auto rounded-lg border">
            {candidates.map((one) => (
              <li key={one.ulid}>
                <label className="flex items-start gap-2 px-3 py-2 text-sm">
                  <input
                    type="checkbox"
                    className="mt-1"
                    checked={!left.includes(one.ulid)}
                    onChange={(event) =>
                      setLeft(
                        event.target.checked
                          ? left.filter((ulid) => ulid !== one.ulid)
                          : [...left, one.ulid],
                      )
                    }
                  />
                  <span className="min-w-0">
                    <span className="block truncate">{one.title || one.text || t('untitled')}</span>
                    <span className="block text-xs text-muted-foreground">
                      {one.publishAt ? sayMoment(one.publishAt, i18n.language, zone) : t('undated')}
                    </span>
                  </span>
                </label>
              </li>
            ))}
          </ul>
        )}
        {elsewhere.length > 0 && (
          <p className="text-xs text-muted-foreground">
            {t('links.others', { count: elsewhere.length })}
          </p>
        )}
      </fieldset>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-day`}>{t('links.lastDay')}</Label>
          <Input
            id={`${id}-day`}
            type="date"
            value={lastDay}
            aria-describedby={`${id}-day-hint`}
            onChange={(event) => setLastDay(event.target.value)}
          />
          <p id={`${id}-day-hint`} className="text-xs text-muted-foreground">
            {t('links.lastDayHint')}
          </p>
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-password`}>{t('links.password')}</Label>
          <Input
            id={`${id}-password`}
            type="password"
            autoComplete="new-password"
            minLength={SHORTEST_PASSWORD}
            disabled={isOpen}
            value={password}
            aria-describedby={`${id}-password-hint`}
            onChange={(event) => setPassword(event.target.value)}
          />
          <p id={`${id}-password-hint`} className="text-xs text-muted-foreground">
            {t(link?.hasPassword ? 'links.passwordKept' : 'links.passwordHint')}
          </p>
          {link?.hasPassword && (
            <label className="flex items-center gap-2 text-xs">
              <input
                type="checkbox"
                checked={isOpen}
                onChange={(event) => setIsOpen(event.target.checked)}
              />
              {t('links.dropPassword')}
            </label>
          )}
        </div>
      </div>
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(save.error, t('links.failed'))}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onDone}>
          {t('links.back')}
        </Button>
        <Button type="submit" disabled={save.isPending || total.length === 0}>
          {t(link ? 'links.save' : 'links.create')}
        </Button>
      </div>
    </form>
  );
}
