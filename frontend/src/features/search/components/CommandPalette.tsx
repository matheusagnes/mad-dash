/**
 * Global command palette (cmdk) over GET /api/v1/search.
 *
 * - opened from the Topbar search button or Cmd/Ctrl+K anywhere in the studio;
 * - the typed term is debounced 250 ms before it becomes a request;
 * - cmdk's own client-side filtering is OFF (`shouldFilter={false}`): the
 *   server already ranked and capped the hits, so re-filtering them locally
 *   would hide rows that matched on a description we do not render;
 * - Enter navigates to the object's natural editing surface.
 *
 * The query state lives in {@link PaletteBody}, which Radix unmounts with the
 * dialog — closing the palette therefore resets it without a reset effect.
 */
import {
  BadgeCheck,
  Boxes,
  Cable,
  ChartColumn,
  Compass,
  Database,
  Folder,
  LayoutDashboard,
  LibraryBig,
  Search,
  Sigma,
} from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useCurrentRole } from '@/features/organizations/queries';
import { useNavigate } from 'react-router';
import { SUBJECT_ICONS } from '@/features/governance/icons';
import { usePaletteGovernance } from '@/features/governance/queries';
import { hrefForSubject, type GovernanceCard } from '@/features/governance/types';
import { debounce } from '@/lib/debounce';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/shared/ui/command';
import { Dialog, DialogContent, DialogTitle } from '@/shared/ui/dialog';
import { useGlobalSearch } from '../queries';
import { RecordHits, useRecords } from './RecordHits';
import { SEARCH_GROUPS, SEARCH_MIN_LENGTH, type SearchGroup, type SearchHit } from '../types';

const GROUP_ICONS: Record<SearchGroup, typeof Search> = {
  dashboards: LayoutDashboard,
  widgets: ChartColumn,
  datasets: Boxes,
  datasources: Cable,
  collections: Folder,
};

/**
 * Where Enter takes each kind of hit: the surface a user actually wants after
 * searching for it. Collections have no page of their own, so they open the
 * dashboards list already narrowed to that folder.
 */
function hrefFor(group: SearchGroup, hit: SearchHit, canEdit: boolean): string {
  switch (group) {
    case 'dashboards':
      return `/dashboards/${hit.ulid}`;
    case 'widgets':
      return `/widgets/${hit.ulid}${canEdit ? '/edit' : ''}`;
    case 'datasets':
      return `/models/${hit.ulid}`;
    case 'datasources':
      return `/connections/${hit.ulid}`;
    case 'collections':
      return `/dashboards?collection=${hit.ulid}`;
  }
}

/** Secondary line: the description, or the group's own metadata when absent. */
function subtitleFor(group: SearchGroup, hit: SearchHit): string {
  if (hit.description) return hit.description;

  const extra = hit.extra ?? {};
  const pick = (key: string) => (typeof extra[key] === 'string' ? (extra[key] as string) : '');

  switch (group) {
    case 'widgets':
      return [pick('kind'), pick('dataset')].filter(Boolean).join(' · ');
    case 'datasets':
      return pick('dataSource');
    case 'datasources':
      return [pick('engine'), pick('status')].filter(Boolean).join(' · ');
    default:
      return '';
  }
}

/**
 * Destinations that are not objects. They are matched locally (there is
 * nothing to rank server-side) and only surface once something is typed, so
 * an empty palette still reads as "search", not as a menu.
 */
/** What has a page for the people of a customer. */
const CUSTOMER_GROUPS: SearchGroup[] = ['dashboards', 'collections'];

const ACTIONS = [
  { href: '/explore', labelKey: 'explore:nav', hintKey: 'explore:palette.hint', icon: Compass },
  { href: '/browse', labelKey: 'browse:nav', hintKey: 'browse:palette.hint', icon: Database },
  { href: '/metrics', labelKey: 'metrics:nav', hintKey: 'metrics:palette', icon: Sigma },
  {
    href: '/library',
    labelKey: 'metrics:library.nav',
    hintKey: 'metrics:library.description',
    icon: LibraryBig,
  },
] as const;

/**
 * Favorites and recents get their OWN palette groups, above the search hits.
 * They are matched locally: both lists are small, already loaded with the
 * palette, and they are the answer to "take me back to the thing I use" —
 * which must work with an empty input, before there is anything to rank.
 */
function GovernanceGroup({
  heading,
  cards,
  onNavigate,
  canEdit,
}: {
  heading: string;
  cards: GovernanceCard[];
  onNavigate: (href: string) => void;
  canEdit: boolean;
}) {
  if (cards.length === 0) return null;

  return (
    <CommandGroup heading={heading}>
      {cards.map((card) => {
        const Icon = SUBJECT_ICONS[card.type];
        return (
          <CommandItem
            key={`gov:${card.type}:${card.ulid}`}
            value={`gov:${card.type}:${card.ulid}`}
            onSelect={() =>
              onNavigate(
                card.type === 'widget' && !canEdit
                  ? `/widgets/${card.ulid}`
                  : hrefForSubject(card.type, card.ulid),
              )
            }
          >
            <Icon className="shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1">
              <span className="block truncate">{card.name}</span>
              <span className="block truncate text-xs text-muted-foreground">
                {card.collection?.name ?? ''}
              </span>
            </span>
            {card.verification?.state === 'verified' && (
              <BadgeCheck aria-hidden className="h-3.5 w-3.5 shrink-0 text-emerald-500" />
            )}
          </CommandItem>
        );
      })}
    </CommandGroup>
  );
}

function PaletteBody({ onNavigate }: { onNavigate: (href: string) => void }) {
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const { external } = useOpenCustomer();
  const { t } = useTranslation('common');
  const { t: tAll } = useTranslation();
  const { t: tGovernance } = useTranslation('governance');
  const { t: tHelp } = useTranslation('help');

  const [input, setInput] = useState('');
  const [term, setTerm] = useState('');

  const applyTerm = useMemo(() => debounce((value: string) => setTerm(value), 250), []);
  useEffect(() => () => applyTerm.cancel(), [applyTerm]);

  const search = useGlobalSearch(term);
  const results = search.data;
  const records = useRecords(term, !external);

  // One small read when the palette opens — favorites and recents at once.
  const governance = usePaletteGovernance(true);

  const groups = useMemo(
    () =>
      SEARCH_GROUPS.map((group) => ({ group, hits: results?.[group] ?? [] })).filter(
        ({ group, hits }) => hits.length > 0 && (!external || CUSTOMER_GROUPS.includes(group)),
      ),
    [results, external],
  );

  const tooShort = input.trim().length < SEARCH_MIN_LENGTH;

  const typed = input.trim().toLowerCase();

  const match = (cards: GovernanceCard[]) =>
    cards
      .filter((card) => !external || card.type === 'dashboard')
      .filter((card) => card.name.toLowerCase().includes(typed))
      .slice(0, 5);
  const favorites = match(governance.data?.favorites ?? []);
  const recents = match(governance.data?.recents ?? []);
  const actions = ACTIONS.map((action) => ({
    ...action,
    label: tAll(action.labelKey),
    hint: tAll(action.hintKey),
  })).filter(
    (action) =>
      !external &&
      typed !== '' &&
      (action.label.toLowerCase().includes(typed) || action.hint.toLowerCase().includes(typed)),
  );

  return (
    <Command shouldFilter={false} loop>
      <CommandInput
        value={input}
        onValueChange={(value) => {
          setInput(value);
          applyTerm(value);
        }}
        placeholder={t('palette.placeholder')}
      />
      <CommandList>
        {actions.length > 0 && (
          <CommandGroup heading={tAll('explore:palette.group')}>
            {actions.map((action) => (
              <CommandItem
                key={action.href}
                value={`action:${action.href}`}
                onSelect={() => onNavigate(action.href)}
              >
                <action.icon aria-hidden className="shrink-0 text-muted-foreground" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate">{action.label}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {action.hint}
                  </span>
                </span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {/* Favorites and recents, above the search hits — the palette is also
            "take me back to what I use", which must work with an empty box. */}
        <GovernanceGroup
          heading={tGovernance('palette.favorites')}
          cards={favorites}
          onNavigate={onNavigate}
          canEdit={canEdit}
        />
        <GovernanceGroup
          heading={tGovernance('palette.recents')}
          cards={recents}
          onNavigate={onNavigate}
          canEdit={canEdit}
        />

        {tooShort && favorites.length === 0 && recents.length === 0 ? (
          // An empty palette should read as "search", and say WHAT it searches
          // — otherwise the first thing a new user meets is a blank box.
          <CommandEmpty>
            <span className="block text-sm text-foreground">{tHelp('empty.palette.title')}</span>
            <span className="mt-1 block text-xs text-muted-foreground">
              {tHelp('empty.palette.description')}
            </span>
            <span className="mt-1 block text-xs text-muted-foreground">
              {t('palette.hint', { count: SEARCH_MIN_LENGTH })}
            </span>
          </CommandEmpty>
        ) : (
          !tooShort &&
          groups.length === 0 &&
          !records.data?.records.length && (
            <CommandEmpty>
              {search.isFetching || records.isFetching ? (
                t('loading')
              ) : (
                <>
                  <span className="block text-sm text-foreground">{t('palette.empty')}</span>
                  <span className="mt-1 block text-xs text-muted-foreground">
                    {tHelp('empty.noResults.description')}
                  </span>
                </>
              )}
            </CommandEmpty>
          )
        )}

        {!tooShort &&
          groups.map(({ group, hits }) => {
            const Icon = GROUP_ICONS[group];
            return (
              <CommandGroup key={group} heading={t(`palette.groups.${group}`)}>
                {hits.map((hit) => {
                  const subtitle = subtitleFor(group, hit);
                  return (
                    <CommandItem
                      key={`${group}:${hit.ulid}`}
                      value={`${group}:${hit.ulid}`}
                      onSelect={() => onNavigate(hrefFor(group, hit, canEdit))}
                    >
                      <Icon aria-hidden className="shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate">{hit.name}</span>
                        {subtitle && (
                          <span className="block truncate text-xs text-muted-foreground">
                            {subtitle}
                          </span>
                        )}
                      </span>
                      {/* The server ranked verified hits first; the marker says
                          why this one is at the top. */}
                      {hit.extra?.verified === true && (
                        <BadgeCheck
                          role="img"
                          aria-label={tGovernance('verified.short')}
                          className="h-3.5 w-3.5 shrink-0 text-emerald-500"
                        />
                      )}
                    </CommandItem>
                  );
                })}
              </CommandGroup>
            );
          })}
        {!tooShort && <RecordHits records={records} onNavigate={onNavigate} />}
      </CommandList>
    </Command>
  );
}

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('common');
  const navigate = useNavigate();

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="overflow-hidden p-0" aria-describedby={undefined}>
        <DialogTitle className="sr-only">{t('palette.title')}</DialogTitle>
        <PaletteBody
          onNavigate={(href) => {
            onOpenChange(false);
            void navigate(href);
          }}
        />
      </DialogContent>
    </Dialog>
  );
}

/**
 * Cmd/Ctrl+K anywhere in the studio. Kept next to the palette so mounting the
 * palette is the only thing a layout has to do.
 */
export function useCommandPaletteShortcut(onOpen: () => void): void {
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== 'k' || !(event.metaKey || event.ctrlKey)) return;
      event.preventDefault();
      onOpen();
    };

    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [onOpen]);
}
