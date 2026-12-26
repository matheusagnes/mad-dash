/** Adds a ready section: the author chooses how it looks and the card of each place. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { useErrorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { useEditorStore } from '../editor-store';
import { MAX_TEXT_TITLE } from '../lib/layout';
import { type Section, sectionItems, SECTIONS } from '../lib/sections';
import { useWidgetLibrary } from '../queries';
import type { WidgetSummary } from '../types';

const NAMES = Object.keys(SECTIONS) as Section[];

export function SectionDialog({ used, onClose }: { used: string[]; onClose: () => void }) {
  const { t } = useTranslation('dash');
  const errorText = useErrorText();
  const [section, setSection] = useState<Section>('numbers');
  const [title, setTitle] = useState('');
  const [cards, setCards] = useState<(WidgetSummary | undefined)[]>([]);
  const [search, setSearch] = useState('');
  const library = useWidgetLibrary(search, true);
  const places = SECTIONS[section];
  const chosen = cards.slice(0, places.length);
  const isTaken = (ulid: string) => chosen.some((card) => card?.ulid === ulid);
  const free = (library.data ?? []).filter(({ ulid }) => !used.includes(ulid));

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('sections.title')}</DialogTitle>
          <DialogDescription>{t('sections.description')}</DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            useEditorStore.getState().addItems(
              sectionItems(
                section,
                title,
                chosen.map((card) => card?.ulid),
              ),
            );
            onClose();
          }}
        >
          <div
            role="radiogroup"
            aria-label={t('sections.title')}
            className="grid gap-2 sm:grid-cols-3"
          >
            {NAMES.map((name) => (
              <label
                key={name}
                className="flex cursor-pointer flex-col gap-2 rounded-md border p-2 text-xs font-medium has-[:checked]:border-primary has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring"
              >
                <input
                  type="radio"
                  name="section"
                  className="sr-only"
                  checked={name === section}
                  onChange={() => setSection(name)}
                />
                <Sketch section={name} />
                {t(`sections.names.${name}`)}
              </label>
            ))}
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="section-title">{t('sections.heading')}</Label>
            <Input
              id="section-title"
              maxLength={MAX_TEXT_TITLE}
              value={title}
              onChange={(event) => setTitle(event.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="section-search">{t('sections.search')}</Label>
            <Input
              id="section-search"
              type="search"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
          {library.isPending ? (
            <Skeleton className="h-32" />
          ) : library.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {errorText(library.error)}
            </p>
          ) : free.length === 0 && !chosen.some(Boolean) ? (
            <p className="text-sm text-muted-foreground">
              {t(search === '' ? 'sections.noCards' : 'modal.empty')}
            </p>
          ) : (
            <div className="grid gap-3 sm:grid-cols-2">
              {places.map((_, i) => (
                <div key={i} className="flex flex-col gap-1">
                  <Label htmlFor={`place-${i}`}>{t('sections.place', { place: i + 1 })}</Label>
                  <select
                    id={`place-${i}`}
                    className="h-10 min-w-0 rounded-md border border-input bg-background px-3 text-sm"
                    value={chosen[i]?.ulid ?? ''}
                    onChange={(event) =>
                      setCards(
                        Array.from({ length: Math.max(cards.length, i + 1) }, (_, at) =>
                          at === i
                            ? [...free, ...chosen].find((card) => card?.ulid === event.target.value)
                            : cards[at],
                        ),
                      )
                    }
                  >
                    <option value="">{t('sections.empty')}</option>
                    {/* The one that is chosen stays, whatever is searched now. */}
                    {[...(chosen[i] ? [chosen[i]] : []), ...free]
                      .filter(({ ulid }, at) => (at === 0 && chosen[i]) || !isTaken(ulid))
                      .map(({ ulid, name }) => (
                        <option key={ulid} value={ulid}>
                          {name}
                        </option>
                      ))}
                  </select>
                </div>
              ))}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={!chosen.some(Boolean)}>
              {t('sections.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function Sketch({ section }: { section: Section }) {
  const places = SECTIONS[section];
  const rows = Math.max(...places.map(({ y, h }) => y + h));
  return (
    <div aria-hidden className={cn('relative w-full', rows > 3 ? 'h-20' : 'h-10')}>
      {places.map(({ x, y, w, h }, i) => (
        <span
          key={i}
          className="absolute p-0.5"
          style={{
            left: `${(x / 12) * 100}%`,
            top: `${(y / rows) * 100}%`,
            width: `${(w / 12) * 100}%`,
            height: `${(h / rows) * 100}%`,
          }}
        >
          <span className="grid h-full place-items-center rounded-sm bg-muted text-[10px] text-muted-foreground">
            {i + 1}
          </span>
        </span>
      ))}
    </div>
  );
}
