import { ArrowLeft, X } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import type { Place, Post } from '@/features/posts/api';
import { usePost } from '@/features/posts/api';
import { TITLES } from '@/features/posts/Mark';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  type AdAccount,
  BOOST_PLACES,
  countriesIn,
  MOST_DAYS,
  useAdAccounts,
  useProposeBoost,
} from './api';

const choose =
  'h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60';

/** /posts/:ulid/boost/:place — how much to spend on a post that is out. It ends in a proposal. */
export function BoostPage() {
  const { t } = useTranslation('ads');
  const { ulid = '', place: chosen = '' } = useParams();
  const post = usePost(ulid);
  const accounts = useAdAccounts();
  const place = post.data?.places.find((one) => one.ulid === chosen);
  const open = (accounts.data ?? []).filter(
    (one) => one.enabled && one.customer?.ulid === post.data?.customer?.ulid,
  );
  const isOut = place?.status === 'published' && BOOST_PLACES.includes(place.network);

  return (
    <div className="mx-auto flex w-full max-w-xl flex-col gap-6">
      <header>
        <Link
          to={`/posts/${ulid}`}
          className="mb-3 inline-flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('boost.back')}
        </Link>
        <h1 className="text-xl font-semibold">{t('kinds.boost')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('boost.hint')}</p>
      </header>
      {(post.isPending || accounts.isPending) && <Skeleton className="h-64 w-full" />}
      {(post.isError || accounts.isError) && (
        <LoadFailed
          retry={() => {
            void post.refetch();
            void accounts.refetch();
          }}
        />
      )}
      {post.data && accounts.data && !isOut && (
        <p className="rounded-lg border p-4 text-sm">{t('boost.notOut')}</p>
      )}
      {post.data && accounts.data && isOut && open.length === 0 && (
        <p className="rounded-lg border p-4 text-sm">{t('boost.noAccount')}</p>
      )}
      {post.data && place && isOut && open.length > 0 && (
        <BoostForm post={post.data} place={place} accounts={open} />
      )}
    </div>
  );
}

function BoostForm({ post, place, accounts }: { post: Post; place: Place; accounts: AdAccount[] }) {
  const { t, i18n } = useTranslation('ads');
  const id = useId();
  const navigate = useNavigate();
  const propose = useProposeBoost();
  const [accountUlid, setAccountUlid] = useState(accounts.length === 1 ? accounts[0].ulid : '');
  const [amount, setAmount] = useState('');
  const [days, setDays] = useState('7');
  const [countries, setCountries] = useState<string[]>([]);
  const [ages, setAges] = useState(['18', '65']);
  const account = accounts.find((one) => one.ulid === accountUlid);
  const known = countriesIn(i18n.language);
  const [ageMin, ageMax] = ages.map(Number);
  const isAge = (age: number) => Number.isInteger(age) && age >= 18 && age <= 65;
  const length = Number(days);
  const isWhole =
    account !== undefined &&
    Number(amount) > 0 &&
    Number.isInteger(length) &&
    length >= 1 &&
    length <= MOST_DAYS &&
    countries.length > 0 &&
    isAge(ageMin) &&
    isAge(ageMax) &&
    ageMin <= ageMax;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        propose.mutate(
          {
            accountUlid,
            place: place.ulid,
            amount: Number(amount),
            days: length,
            countries,
            ageMin,
            ageMax,
          },
          { onSuccess: ({ ulid }) => navigate(`/campaigns/${ulid}`) },
        );
      }}
    >
      <div className="rounded-lg border p-3 text-sm">
        <p className="font-medium">
          {place.profileName} ({TITLES[place.network] ?? place.network})
        </p>
        <p className="mt-1 line-clamp-4 whitespace-pre-line break-words text-muted-foreground">
          {place.sentText ?? post.text}
        </p>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-account`}>{t('account')}</Label>
        <select
          id={`${id}-account`}
          className={choose}
          value={accountUlid}
          onChange={(event) => setAccountUlid(event.target.value)}
        >
          <option value="">{t('choose')}</option>
          {accounts.map((one) => (
            <option key={one.ulid} value={one.ulid}>
              {one.name}
            </option>
          ))}
        </select>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-amount`}>
            {account ? t('boost.amountIn', { currency: account.currency }) : t('boost.amount')}
          </Label>
          <Input
            id={`${id}-amount`}
            type="number"
            min={0}
            step="any"
            value={amount}
            onChange={(event) => setAmount(event.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-days`}>{t('boost.days', { most: MOST_DAYS })}</Label>
          <Input
            id={`${id}-days`}
            type="number"
            min={1}
            max={MOST_DAYS}
            value={days}
            onChange={(event) => setDays(event.target.value)}
          />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-countries`}>{t('boost.countries')}</Label>
        <select
          id={`${id}-countries`}
          className={choose}
          value=""
          disabled={countries.length >= 25}
          onChange={(event) => setCountries([...countries, event.target.value])}
        >
          <option value="">{t('boost.addCountry')}</option>
          {known
            .filter(({ code }) => !countries.includes(code))
            .map(({ code, name }) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
        </select>
        {countries.length > 0 && (
          <ul className="flex flex-wrap gap-2">
            {countries.map((code) => {
              const name = known.find((one) => one.code === code)?.name ?? code;
              return (
                <li
                  key={code}
                  className="flex items-center gap-1 rounded-md border py-0.5 pl-2 pr-1 text-sm"
                >
                  {name}
                  <button
                    type="button"
                    aria-label={t('boost.removeCountry', { name })}
                    className="rounded p-1 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    onClick={() => setCountries(countries.filter((one) => one !== code))}
                  >
                    <X aria-hidden className="h-3.5 w-3.5" />
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </div>
      <fieldset className="grid grid-cols-2 gap-4">
        <legend className="mb-1.5 text-sm font-medium">{t('boost.ages')}</legend>
        {(['from', 'to'] as const).map((which, index) => (
          <div key={which} className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-${which}`} className="text-xs font-normal text-muted-foreground">
              {t(`boost.${which}`)}
            </Label>
            <Input
              id={`${id}-${which}`}
              type="number"
              min={18}
              max={65}
              value={ages[index]}
              onChange={(event) => setAges(ages.with(index, event.target.value))}
            />
          </div>
        ))}
      </fieldset>
      <p className="text-xs text-muted-foreground">{t('boost.notFor')}</p>
      {propose.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(propose.error)}
        </p>
      )}
      <Button type="submit" className="self-start" disabled={!isWhole || propose.isPending}>
        {t('review')}
      </Button>
    </form>
  );
}
