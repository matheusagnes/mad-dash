import { ExternalLink, Megaphone, RefreshCw } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { BOOST_PLACES } from '@/features/ads/api';
import { errorText } from '@/lib/error-text';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  type MediaFile,
  type MediaRef,
  type Network,
  type NetworkField,
  type Place,
  type Post,
  type Profile,
  useChoices,
  useLookAgain,
  useResolve,
} from './api';
import { NetworkMark, shownStatus, StatusDot, TITLES } from './Mark';
import { Preview } from './Preview';
import { area, choose } from './styles';
import { lengthOf, sayProblem, sayReason } from './text';

export interface DraftPlace {
  profileUlid: string;
  kind: string;
  /** Null when it says the same as the post. */
  text: string | null;
  options: Record<string, string>;
}

/** The post in one page: how it looks there, what is only for it, and what became of it. */
export function PlaceCard({
  post,
  place,
  stored,
  isSaved,
  profile,
  network,
  final,
  shared,
  media,
  alts,
  onChange,
}: {
  post: Post | undefined;
  place: DraftPlace;
  stored: Place | undefined;
  isSaved: boolean;
  profile: Profile;
  network: Network;
  /** The text with the values of the variables. */
  final: string;
  shared: string;
  media: MediaFile[];
  alts: MediaRef[];
  onChange: (change: Partial<DraftPlace>) => void;
}) {
  const { t } = useTranslation('posts');
  const id = useId();
  const [isOpen, setIsOpen] = useState(false);
  const rules = network.kinds.find((one) => one.kind === place.kind) ?? network.kinds[0];
  const isLive = network.fields.some((field) => field.live);
  const choices = useChoices(profile.ulid, isLive);
  const isOut = stored?.status === 'published';
  // What the network is being asked about cannot become another thing.
  const isClosed = isOut || stored?.status === 'publishing' || stored?.status === 'unknown';
  const size = lengthOf(final, rules.unit);
  const isLong = rules.text > 0 && size > rules.text;
  // What the server found is of what it has, and not of what is being typed.
  const problems = isSaved ? (stored?.problems ?? []) : [];

  return (
    <article aria-labelledby={`${id}-name`} className="rounded-lg border">
      <header className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <NetworkMark network={profile.network} />
        <h3 id={`${id}-name`} className="min-w-0 flex-1 truncate text-sm font-medium">
          {profile.name}
        </h3>
        {stored && <StatusDot status={shownStatus(stored)} />}
      </header>
      {post && stored && <Outcome post={post} place={stored} />}
      <div className="grid gap-4 p-3 sm:grid-cols-[minmax(0,15rem)_minmax(0,1fr)]">
        <Preview
          network={profile.network}
          kind={place.kind}
          name={profile.name}
          text={isOut ? (stored.sentText ?? final) : final}
          title={place.options.title ?? ''}
          link={place.options.link ?? ''}
          media={media}
          alts={alts}
        />
        <fieldset disabled={isClosed} className="flex min-w-0 flex-col gap-3">
          <legend className="sr-only">{t('onlyHere', { name: profile.name })}</legend>
          {network.kinds.length > 1 && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-kind`}>{t('kind')}</Label>
              <select
                id={`${id}-kind`}
                className={choose}
                value={place.kind}
                onChange={(event) => onChange({ kind: event.target.value })}
              >
                {network.kinds.map((one) => (
                  <option key={one.kind} value={one.kind}>
                    {t(`kinds.${profile.network}_${one.kind}`, {
                      defaultValue: t(`kinds.${one.kind}`),
                    })}
                  </option>
                ))}
              </select>
            </div>
          )}
          {!rules.wordless && (
            <p
              className={cn(
                'text-xs tabular-nums text-muted-foreground',
                isLong && 'font-medium text-destructive',
              )}
            >
              {rules.text > 0
                ? t(isLong ? 'tooLong' : 'counted', { size, most: rules.text })
                : t('countedAlone', { size })}
            </p>
          )}
          {problems.length > 0 && (
            <ul className="list-disc space-y-1 pl-4 text-sm text-destructive">
              {problems.map((one, index) => (
                <li key={index}>{sayProblem(one, t)}</li>
              ))}
            </ul>
          )}
          {!isSaved && <p className="text-xs text-muted-foreground">{t('checkedOnSave')}</p>}
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="self-start"
            aria-expanded={isOpen}
            onClick={() => setIsOpen(!isOpen)}
          >
            {t(isOpen ? 'fewer' : 'adjust')}
          </Button>
          {isOpen && (
            <>
              {!rules.wordless && (
                <div className="flex flex-col gap-1.5">
                  <label className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={place.text !== null}
                      onCheckedChange={(checked) =>
                        onChange({ text: checked === true ? shared : null })
                      }
                    />
                    {t('ownText')}
                  </label>
                  {place.text !== null && (
                    <textarea
                      aria-label={t('textIn', { name: profile.name })}
                      rows={5}
                      className={area}
                      value={place.text}
                      onChange={(event) => onChange({ text: event.target.value })}
                    />
                  )}
                </div>
              )}
              {network.fields.map((field) => (
                <OptionField
                  key={field.name}
                  network={profile.network}
                  field={field}
                  value={place.options[field.name] ?? ''}
                  choices={field.live ? choices.data?.[field.name] : undefined}
                  isOff={choices.data?.[field.name]?.length === 0}
                  onChange={(value) => {
                    const options = { ...place.options, [field.name]: value };
                    if (value === '') delete options[field.name];
                    onChange({ options });
                  }}
                />
              ))}
              {isLive && choices.isError && (
                <p role="alert" className="text-sm text-destructive">
                  {errorText(choices.error, t('noChoices'))}
                </p>
              )}
            </>
          )}
        </fieldset>
      </div>
    </article>
  );
}

function OptionField({
  network,
  field,
  value,
  choices,
  isOff,
  onChange,
}: {
  network: string;
  field: NetworkField;
  value: string;
  choices: { value: string; label: string }[] | undefined;
  /** The network says that this page cannot have it. */
  isOff: boolean;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation('posts');
  const id = useId();
  const label = t(`fields.${network}_${field.name}`, { defaultValue: t(`fields.${field.name}`) });
  const isYesOnly = field.kind === 'yes' && !field.required;
  if (isYesOnly) {
    return (
      <label className="flex items-center gap-2 text-sm">
        <Checkbox
          checked={value === 'true'}
          disabled={isOff}
          onCheckedChange={(checked) => onChange(checked === true ? 'true' : '')}
        />
        {label}
      </label>
    );
  }
  const offered =
    field.kind === 'yes'
      ? ['true', 'false'].map((one) => ({ value: one, label: t(`choices.${one}`) }))
      : (choices ?? field.choices.map((one) => ({ value: one, label: one }))).map((one) => ({
          value: one.value,
          label: t(`choices.${one.value}`, { defaultValue: one.label }),
        }));
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>
        {label}
        {field.required && <span aria-hidden> *</span>}
      </Label>
      {field.kind === 'choice' || field.kind === 'yes' ? (
        <select
          id={id}
          required={field.required}
          className={choose}
          value={value}
          onChange={(event) => onChange(event.target.value)}
        >
          <option value="">{t('choose')}</option>
          {value !== '' && !offered.some((one) => one.value === value) && (
            <option value={value}>{value}</option>
          )}
          {offered.map((one) => (
            <option key={one.value} value={one.value}>
              {one.label}
            </option>
          ))}
        </select>
      ) : (
        <Input
          id={id}
          type={field.kind === 'link' ? 'url' : 'text'}
          maxLength={field.max || undefined}
          value={value}
          onChange={(event) => onChange(event.target.value)}
        />
      )}
    </div>
  );
}

/** What became of the post in one page, and what a person can do about it. */
function Outcome({ post, place }: { post: Post; place: Place }) {
  const { t } = useTranslation('posts');
  const look = useLookAgain(post.ulid);
  const resolve = useResolve(post.ulid);
  const failed = { onError: (error: Error) => void toast.error(errorText(error)) };
  const busy = look.isPending || resolve.isPending;
  const canBoost = BOOST_PLACES.includes(place.network) && place.kind !== 'story';
  if (place.status === 'published' && (place.url || canBoost)) {
    return (
      <p className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b px-3 py-2 text-sm">
        {place.url && (
          <a
            href={place.url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 underline"
          >
            <ExternalLink aria-hidden className="h-3.5 w-3.5" />
            {t('seeThere')}
          </a>
        )}
        {canBoost && (
          <Link
            to={`/posts/${post.ulid}/boost/${place.ulid}`}
            className="inline-flex items-center gap-1.5 underline"
          >
            <Megaphone aria-hidden className="h-3.5 w-3.5" />
            {t('ads:kinds.boost')}…
          </Link>
        )}
      </p>
    );
  }
  if (place.status === 'failed' && place.error) {
    return (
      <p role="status" className="border-b px-3 py-2 text-sm">
        {sayReason(place.error, t)}
        {place.errorReason && <span className="text-muted-foreground"> ({place.errorReason})</span>}
      </p>
    );
  }
  if (place.status !== 'unknown') return null;
  return (
    <div role="status" className="flex flex-col gap-2 border-b px-3 py-3 text-sm">
      <p className="font-medium">{t('unknown.title')}</p>
      <p className="text-muted-foreground">
        {t(place.asking ? 'unknown.asking' : 'unknown.hint', {
          name: `${TITLES[place.network] ?? place.network} (${place.profileName})`,
        })}
      </p>
      {!place.asking && post.canConfirm && (
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => resolve.mutate({ place: place.ulid, isOut: true }, failed)}
          >
            {t('unknown.isOut')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => resolve.mutate({ place: place.ulid, isOut: false }, failed)}
          >
            {t('unknown.notOut')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() => look.mutate(place.ulid, failed)}
          >
            <RefreshCw aria-hidden className="h-3.5 w-3.5" />
            {t('unknown.ask')}
          </Button>
        </div>
      )}
    </div>
  );
}
