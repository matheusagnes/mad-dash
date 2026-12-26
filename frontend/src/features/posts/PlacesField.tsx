import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import type { Network, Profile } from './api';
import { NetworkMark } from './Mark';
import type { DraftPlace } from './PlaceCard';

/** Where the post goes: the pages of the customer that an administrator turned on. */
export function PlacesField({
  networks,
  profiles,
  others,
  places,
  isFixed,
  onChange,
}: {
  networks: Network[];
  profiles: Profile[];
  /** Why there may be none here: the pages that are on are not of this customer. */
  others: 'noProfileHere' | 'noProfileOfCustomer' | null;
  places: DraftPlace[];
  isFixed: (profile: string) => boolean;
  onChange: (places: DraftPlace[]) => void;
}) {
  const { t } = useTranslation('posts');
  const has = (profile: Profile) => places.some((one) => one.profileUlid === profile.ulid);
  const shown = profiles.filter((one) => one.enabled || has(one));
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-2 text-sm font-medium">{t('where')}</legend>
      {shown.length === 0 && (
        <p className="text-sm text-muted-foreground">{t(others ?? 'noProfile')}</p>
      )}
      <div className="flex flex-wrap gap-2">
        {shown.map((profile) => {
          const kinds = networks.find((one) => one.name === profile.network)?.kinds ?? [];
          return (
            <label
              key={profile.ulid}
              className="flex min-h-10 cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm has-[:disabled]:opacity-60"
            >
              <Checkbox
                checked={has(profile)}
                disabled={isFixed(profile.ulid)}
                onCheckedChange={(checked) =>
                  onChange(
                    checked === true
                      ? [
                          ...places,
                          {
                            profileUlid: profile.ulid,
                            kind: kinds[0]?.kind ?? 'feed',
                            text: null,
                            options: {},
                          },
                        ]
                      : places.filter((one) => one.profileUlid !== profile.ulid),
                  )
                }
              />
              <NetworkMark network={profile.network} />
              <span className="break-words">{profile.name}</span>
            </label>
          );
        })}
      </div>
    </fieldset>
  );
}
