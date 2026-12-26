/** The tree of the folders that somebody may write in, to choose one. */
import { Lock } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { collectionColorVar } from '../colors';
import { useCollections } from '../queries';
import { inOrder, pathTo } from '../tree';
import { nameOf } from '../names';

/** More than these are found by typing. */
const MANY = 8;

export function CollectionPicker({
  value,
  onChange,
  not = [],
}: {
  /** Null is no folder at all, and undefined, nothing chosen yet. */
  value: string | null | undefined;
  onChange: (value: string | null) => void;
  /** Folders that cannot be chosen, with what is in them. */
  not?: string[];
}) {
  const { t } = useTranslation('common');
  const name = useId();
  const [typed, type] = useState('');
  const collections = useCollections();
  const all = collections.data ?? [];
  if (collections.isPending) return <Skeleton className="h-32" />;

  const wanted = typed.trim().toLocaleLowerCase();
  const found = inOrder(all).filter(({ collection }) =>
    nameOf(collection, t).toLocaleLowerCase().includes(wanted),
  );
  const option = (
    ulid: string | null,
    label: string,
    more: React.ReactNode,
    depth = 0,
    closed = false,
  ) => (
    <label
      key={ulid ?? 'none'}
      className={cn(
        'flex min-h-9 cursor-pointer items-center gap-2 rounded-md px-2 text-sm hover:bg-accent has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring',
        closed && 'cursor-not-allowed opacity-50 hover:bg-transparent',
      )}
      style={{ paddingInlineStart: `${0.5 + depth * 1.25}rem` }}
    >
      <input
        type="radio"
        name={name}
        className="accent-primary"
        checked={value === ulid}
        disabled={closed}
        onChange={() => onChange(ulid)}
      />
      {more}
      <span className="min-w-0 flex-1 truncate">{label}</span>
    </label>
  );

  return (
    <div className="flex flex-col gap-2">
      {all.length > MANY && (
        <Input
          type="search"
          value={typed}
          aria-label={t('collections.search')}
          placeholder={t('collections.search')}
          onChange={(event) => type(event.target.value)}
        />
      )}
      <div
        role="radiogroup"
        aria-label={t('collections.label')}
        className="max-h-72 overflow-y-auto"
      >
        {wanted === '' && option(null, t('collections.none'), null)}
        {found.map(({ collection, depth }) =>
          option(
            collection.ulid,
            // Found by its name, it is not under the ones around it.
            wanted === ''
              ? nameOf(collection, t)
              : pathTo(all, collection.ulid)
                  .map((one) => nameOf(one, t))
                  .join(' / '),
            <>
              <span
                aria-hidden
                className="h-2 w-2 shrink-0 rounded-full"
                style={{ backgroundColor: collectionColorVar(collection.color) }}
              />
              {collection.restricted && (
                <Lock
                  role="img"
                  aria-label={t('access.restrictedBadge')}
                  className="h-3 w-3 shrink-0 text-muted-foreground"
                />
              )}
            </>,
            wanted === '' ? depth : 0,
            collection.permissions?.canEdit === false ||
              pathTo(all, collection.ulid).some(({ ulid }) => not.includes(ulid)),
          ),
        )}
        {wanted !== '' && found.length === 0 && (
          <p className="p-2 text-sm text-muted-foreground">{t('collections.nothingFound')}</p>
        )}
      </div>
    </div>
  );
}
