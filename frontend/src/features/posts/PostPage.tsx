import { ArrowLeft, Sparkles } from 'lucide-react';
import { useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useBlocker, useNavigate, useParams, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import { LoadFailed } from '@/features/account/LoadFailed';
import { ConfirmDialog } from '@/features/connectors/ConfirmDialog';
import { CustomerField } from '@/features/customers/CustomerField';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  canBeConfirmed,
  type MediaFile,
  type Network,
  type Post,
  type PostPayload,
  type Profile,
  type Snippet,
  useCancelPost,
  useDeletePost,
  useNetworks,
  usePost,
  useProfiles,
  useSavePost,
  useSnippets,
} from './api';
import { CaptionDialog } from './CaptionDialog';
import { shownStatus, shownStatusOf, StatusDot } from './Mark';
import { MediaField } from './MediaField';
import { LinksDialog } from './LinksDialog';
import { Notes } from './Notes';
import { PlaceCard, type DraftPlace } from './PlaceCard';
import { PlacesField } from './PlacesField';
import { PublishDialog } from './PublishDialog';
import { SnippetMenu } from './SnippetMenu';
import { area } from './styles';
import { filled } from './text';
import { momentOf, sayMoment, useZone, wallOf } from './zone';

/** /posts/new and /posts/:ulid — writing a post, seeing it in each network, and confirming it. */
export function PostPage() {
  const { t } = useTranslation('posts');
  const { ulid } = useParams();
  const [query] = useSearchParams();
  const zone = useZone();
  const post = usePost(ulid);
  const networks = useNetworks();
  const profiles = useProfiles();
  const snippets = useSnippets();
  const all = [networks, profiles, snippets, ...(ulid ? [post] : [])];

  return (
    <div className="relative mx-auto flex w-full max-w-6xl flex-col gap-5">
      <Link
        to="/posts"
        className="inline-flex items-center gap-1.5 self-start text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft aria-hidden className="h-4 w-4" />
        {t('nav')}
      </Link>
      {all.some((one) => one.isError) ? (
        <LoadFailed retry={() => all.forEach((one) => void one.refetch())} />
      ) : networks.data && profiles.data && snippets.data && (post.data || !ulid) ? (
        <Editor
          key={ulid ?? 'new'}
          post={post.data}
          day={query.get('day') ?? ''}
          networks={networks.data}
          profiles={profiles.data}
          snippets={snippets.data}
          zone={zone}
        />
      ) : (
        <Skeleton className="h-96 w-full" />
      )}
    </div>
  );
}

interface Draft {
  title: string;
  text: string;
  customer: string;
  /** On the clock of the organization, or empty for a post without a time. */
  at: string;
  files: { file: string; alt: string }[];
  places: DraftPlace[];
}

function draftOf(post: Post | undefined, day: string, zone: string): Draft {
  if (!post) {
    const at = /^\d{4}-\d{2}-\d{2}$/.test(day) ? `${day}T09:00` : '';
    return { title: '', text: '', customer: '', at, files: [], places: [] };
  }
  return {
    title: post.title,
    text: post.text,
    customer: post.customer?.ulid ?? '',
    at: post.publishAt ? wallOf(post.publishAt, zone) : '',
    files: post.files,
    places: post.places
      .filter((place) => place.profileUlid !== null)
      .map(({ profileUlid, kind, text, options }) => ({
        profileUlid: profileUlid!,
        kind,
        text,
        options,
      })),
  };
}

function Editor({
  post,
  day,
  networks,
  profiles,
  snippets,
  zone,
}: {
  post: Post | undefined;
  day: string;
  networks: Network[];
  profiles: Profile[];
  snippets: Snippet[];
  zone: string;
}) {
  const { t, i18n } = useTranslation('posts');
  const navigate = useNavigate();
  const id = useId();
  const [saved, setSaved] = useState(() => draftOf(post, day, zone));
  const [draft, setDraft] = useState(saved);
  const [files, setFiles] = useState<MediaFile[]>(post?.media ?? []);
  const [open, setOpen] = useState<'caption' | 'delete' | 'links' | null>(null);
  // As the server has it, which is what a person confirms.
  const [confirming, setConfirming] = useState<Post | null>(null);
  const text = useRef<HTMLTextAreaElement>(null);
  const save = useSavePost();
  const cancel = useCancelPost(post?.ulid ?? '');
  const remove = useDeletePost();
  const change = (part: Partial<Draft>) => setDraft((before) => ({ ...before, ...part }));

  const isDirty = JSON.stringify(draft) !== JSON.stringify(saved);
  const leaving = useRef(false);
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      isDirty && !leaving.current && currentLocation.pathname !== nextLocation.pathname,
  );
  useEffect(() => {
    if (!isDirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [isDirty]);

  const statuses = post?.places.map((place) => place.status) ?? [];
  // The network is being asked about exactly this, so it cannot become another thing.
  const isClosed = statuses.some((status) => status === 'publishing' || status === 'unknown');
  const isOut = statuses.includes('published');
  const isWaiting = statuses.includes('scheduled');
  const isHeld = post?.places.some((place) => place.held) ?? false;
  const canGo = post?.places.some(canBeConfirmed) ?? false;
  const offered = profiles.filter((one) => (one.customer?.ulid ?? '') === draft.customer);
  const media = draft.files
    .map((one) => files.find((file) => file.ulid === one.file))
    .filter((one) => one !== undefined);

  const store = (then?: (made: Post) => void) => {
    const { customer, at, ...rest } = draft;
    const body: PostPayload & { ulid?: string } = {
      ...rest,
      ulid: post?.ulid,
      customerUlid: customer || null,
      publishAt: at ? momentOf(at, zone) : null,
    };
    save.mutate(body, {
      onSuccess: (made) => {
        const next = draftOf(made, '', zone);
        setSaved(next);
        setDraft(next);
        setFiles((before) => [
          ...made.media,
          ...before.filter((file) => !made.media.some((one) => one.ulid === file.ulid)),
        ]);
        if (!post) {
          leaving.current = true;
          void navigate(`/posts/${made.ulid}`, { replace: true });
        }
        then?.(made);
      },
    });
  };

  const insert = (words: string) => {
    const from = text.current?.selectionStart ?? draft.text.length;
    const to = text.current?.selectionEnd ?? from;
    change({ text: draft.text.slice(0, from) + words + draft.text.slice(to) });
    requestAnimationFrame(() => {
      text.current?.focus();
      text.current?.setSelectionRange(from + words.length, from + words.length);
    });
  };
  const busy = save.isPending || cancel.isPending || remove.isPending;

  return (
    <>
      <header className="flex flex-wrap items-center gap-3">
        <h1 className="min-w-0 flex-1 basis-56 break-words text-xl font-semibold">
          {post ? post.title || t('untitled') : t('new')}
        </h1>
        {post && <StatusDot status={shownStatusOf(post)} />}
        {post && !isOut && !isClosed && (
          <Button
            variant="ghost"
            className="text-destructive"
            disabled={busy}
            onClick={() => setOpen('delete')}
          >
            {t('common:delete')}
          </Button>
        )}
        {isWaiting && (
          <Button
            variant="outline"
            disabled={busy}
            onClick={() =>
              cancel.mutate(undefined, {
                onSuccess: () => toast.success(t('cancelled')),
                onError: (error) => toast.error(errorText(error)),
              })
            }
          >
            {t('cancel')}
          </Button>
        )}
        <Button
          variant={post ? 'outline' : 'default'}
          disabled={busy || !isDirty || isClosed}
          onClick={() => store()}
        >
          {t(save.isPending ? 'saving' : 'save')}
        </Button>
        {canGo && post?.canConfirm && (
          <Button
            disabled={busy || isClosed}
            onClick={() => (isDirty ? store(setConfirming) : setConfirming(post))}
          >
            {t(draft.at ? 'schedule' : 'publishNow')}
          </Button>
        )}
      </header>

      {save.isError && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {errorText(save.error, t('notSaved'))}
        </p>
      )}
      {isWaiting && post?.publishAt && (
        <p className="rounded-lg border p-3 text-sm">
          {t(isDirty ? 'confirmedAndChanging' : isHeld ? 'held' : 'confirmedFor', {
            at: sayMoment(post.publishAt, i18n.language, zone),
          })}
        </p>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
        <fieldset disabled={isClosed} className="flex min-w-0 flex-col gap-5">
          <legend className="sr-only">{t('content')}</legend>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>{t('title')}</Label>
            <Input
              id={`${id}-title`}
              maxLength={200}
              placeholder={t('titleHint')}
              value={draft.title}
              onChange={(event) => change({ title: event.target.value })}
            />
          </div>
          <CustomerField
            isNew={!post}
            now={post?.customer}
            value={draft.customer}
            disabled={isOut}
            onChange={(customer) =>
              // The pages and the files are of the customer from before.
              change({
                customer,
                places: [],
                files: draft.files.filter((one) =>
                  files.some((file) => file.ulid === one.file && file.customerUlid === null),
                ),
              })
            }
          />
          <PlacesField
            networks={networks}
            profiles={offered}
            others={
              !profiles.some((one) => one.enabled)
                ? null
                : draft.customer
                  ? 'noProfileOfCustomer'
                  : 'noProfileHere'
            }
            places={draft.places}
            isFixed={(profile) =>
              post?.places.some(
                (place) => place.profileUlid === profile && place.status === 'published',
              ) ?? false
            }
            onChange={(places) => change({ places })}
          />
          <div className="flex flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <Label htmlFor={`${id}-text`} className="mr-auto">
                {t('text')}
              </Label>
              <SnippetMenu snippets={snippets} customer={draft.customer} onChoose={insert} />
              <Button type="button" size="sm" variant="ghost" onClick={() => setOpen('caption')}>
                <Sparkles aria-hidden className="h-4 w-4" />
                {t('caption.open')}
              </Button>
            </div>
            <textarea
              ref={text}
              id={`${id}-text`}
              rows={7}
              className={area}
              value={draft.text}
              onChange={(event) => change({ text: event.target.value })}
            />
          </div>
          <MediaField
            customer={draft.customer}
            files={files}
            chosen={draft.files}
            onFound={(found) =>
              setFiles((before) => [...before.filter((one) => one.ulid !== found.ulid), found])
            }
            onChange={(chosen) =>
              setDraft((before) => ({ ...before, files: chosen(before.files) }))
            }
          />
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-at`}>{t('at')}</Label>
            <div className="flex flex-wrap gap-2">
              <Input
                id={`${id}-at`}
                type="datetime-local"
                className="w-auto"
                aria-describedby={`${id}-at-hint`}
                value={draft.at}
                onChange={(event) => change({ at: event.target.value })}
              />
              {draft.at !== '' && (
                <Button type="button" variant="ghost" onClick={() => change({ at: '' })}>
                  {t('noTime')}
                </Button>
              )}
            </div>
            <p id={`${id}-at-hint`} className="text-xs text-muted-foreground">
              {t('atHint', { zone: zone.replace(/_/g, ' ') })}
            </p>
          </div>
        </fieldset>

        <section aria-labelledby={`${id}-places`} className="flex min-w-0 flex-col gap-3">
          <h2 id={`${id}-places`} className="text-base font-semibold">
            {t('inEach')}
          </h2>
          {draft.places.length === 0 && (
            <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
              {t('chooseFirst')}
            </p>
          )}
          {draft.places.map((place, index) => {
            const profile = profiles.find((one) => one.ulid === place.profileUlid);
            const network = networks.find((one) => one.name === profile?.network);
            if (!profile || !network) return null;
            return (
              <PlaceCard
                key={place.profileUlid}
                post={post}
                place={place}
                stored={post?.places.find((one) => one.profileUlid === place.profileUlid)}
                isSaved={!isDirty}
                profile={profile}
                network={network}
                final={filled(place.text ?? draft.text, snippets, draft.customer)}
                shared={draft.text}
                media={media}
                alts={draft.files}
                onChange={(changed) =>
                  setDraft((before) => ({
                    ...before,
                    places: before.places.map((one, at) =>
                      at === index ? { ...one, ...changed } : one,
                    ),
                  }))
                }
              />
            );
          })}
          {post?.places
            .filter((place) => place.profileUlid === null)
            .map((place) => (
              <p key={place.ulid} className="rounded-lg border p-3 text-sm">
                {t('goneProfile', { name: place.profileName })}{' '}
                <StatusDot status={shownStatus(place)} />
              </p>
            ))}
        </section>
      </div>
      {post && <Notes post={post} isDirty={isDirty} zone={zone} />}
      {post && !isOut && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="self-start"
          disabled={isDirty}
          onClick={() => setOpen('links')}
        >
          {t('links.send')}
        </Button>
      )}
      {post && open === 'links' && (
        <LinksDialog posts={[post]} only={post.ulid} zone={zone} onClose={() => setOpen(null)} />
      )}

      {open === 'caption' && (
        <CaptionDialog
          text={draft.text}
          networks={[
            ...new Set(
              draft.places
                .map((place) => profiles.find((one) => one.ulid === place.profileUlid)?.network)
                .filter((one) => one !== undefined),
            ),
          ]}
          onChoose={(chosen) => {
            change({ text: chosen });
            setOpen(null);
          }}
          onClose={() => setOpen(null)}
        />
      )}
      {confirming && (
        <PublishDialog post={confirming} zone={zone} onClose={() => setConfirming(null)} />
      )}
      {open === 'delete' && post && (
        <ConfirmDialog
          title={t('deleteTitle')}
          hint={t('deleteHint')}
          action={t('common:delete')}
          busy={remove.isPending}
          error={remove.error}
          onClose={() => setOpen(null)}
          onConfirm={() =>
            remove.mutate(post.ulid, {
              onSuccess: () => {
                leaving.current = true;
                void navigate('/posts', { replace: true });
              },
            })
          }
        />
      )}
      {blocker.state === 'blocked' && (
        <ConfirmDialog
          title={t('leaveTitle')}
          hint={t('leaveHint')}
          action={t('leave')}
          busy={false}
          error={null}
          onClose={() => blocker.reset()}
          onConfirm={() => blocker.proceed()}
        />
      )}
    </>
  );
}
