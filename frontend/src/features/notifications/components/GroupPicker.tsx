// The groups of people that get something by email. Who is in them is seen when it is sent.
import { Users } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { useRecipientGroups } from '../queries';

interface Props {
  idPrefix: string;
  value: string[];
  onChange: (groups: string[]) => void;
}

export function GroupPicker({ value, onChange, idPrefix }: Props) {
  const { t } = useTranslation('notifications');
  const query = useRecipientGroups();

  // An organization without groups has nothing to choose here.
  if (query.isSuccess && query.data.length === 0) return null;

  return (
    <fieldset className="space-y-1.5">
      <legend className="text-xs font-medium">{t('groups.label')}</legend>
      {query.isPending && <Skeleton className="h-10" />}
      {query.isError && (
        <p role="alert" className="text-[10px] text-destructive">
          {t('groups.loadFailed')}
        </p>
      )}
      <ul className="max-h-40 space-y-1 overflow-y-auto">
        {query.data?.map((group) => {
          const id = `${idPrefix}-group-${group.ulid}`;
          return (
            <li key={group.ulid} className="flex items-center gap-2">
              <Checkbox
                id={id}
                checked={value.includes(group.ulid)}
                onCheckedChange={(checked) =>
                  onChange(
                    checked === true
                      ? [...value, group.ulid]
                      : value.filter((one) => one !== group.ulid),
                  )
                }
              />
              <label htmlFor={id} className="flex min-w-0 flex-1 items-center gap-1.5 text-xs">
                <Users className="h-3 w-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                <span className="truncate font-medium">{group.name}</span>
                <span className="shrink-0 text-[10px] text-muted-foreground">
                  {t('groups.people', { count: group.people })}
                </span>
              </label>
            </li>
          );
        })}
      </ul>
      <p className="text-[10px] text-muted-foreground">{t('groups.hint')}</p>
    </fieldset>
  );
}
