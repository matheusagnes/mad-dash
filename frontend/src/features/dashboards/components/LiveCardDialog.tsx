/** Quotes, or the weather in a city, in a dashboard. */
import { Check } from 'lucide-react';
import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BRAZIL_STATES } from '@/shared/blocks/brazil-states';
import { useOutlines } from '@/shared/blocks/use-outlines';
import { LiveCard } from '@/shared/layout/LiveCard';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Command, CommandInput, CommandItem, CommandList } from '@/shared/ui/command';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { dashboardsApi } from '../api';
import { askLive, stateOf } from '../lib/live';
import { MAX_TEXT_TITLE } from '../lib/layout';
import type { LiveChoice, TextItem } from '../types';

export type LiveFields = Pick<TextItem, 'title' | 'live'>;

export const QUOTES = ['usd', 'eur', 'gbp', 'selic', 'cdi', 'ipca', 'ipca12', 'igpm'];
const STATES = Object.keys(BRAZIL_STATES).sort();
/** Minas Gerais has more than 800. */
const MAX_VISIBLE = 50;

const plain = (text: string) =>
  text
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase();

interface Props {
  item?: TextItem;
  onSave: (fields: LiveFields) => void;
  onClose: () => void;
}

export function LiveCardDialog({ item, onSave, onClose }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [title, setTitle] = useState(item?.title ?? '');
  const [kind, setKind] = useState<'quotes' | 'city'>(item?.live?.city ? 'city' : 'quotes');
  const [quotes, setQuotes] = useState(item?.live?.quotes ?? ['usd', 'eur']);
  const [city, setCity] = useState(item?.live?.city ?? '');
  const [state, setState] = useState(stateOf(city));
  const live: LiveChoice = kind === 'city' ? { city } : { quotes };
  const canSave = kind === 'city' ? city !== '' : quotes.length > 0;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSave) return;
    onSave({ title: title.trim(), live });
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <form className="flex min-w-0 flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{t(item ? 'live.edit' : 'live.new')}</DialogTitle>
            <DialogDescription>{t('live.description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>{t('live.title')}</Label>
            <Input
              id={`${id}-title`}
              value={title}
              maxLength={MAX_TEXT_TITLE}
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-kind`}>{t('live.kind')}</Label>
            <Select value={kind} onValueChange={(next) => setKind(next as typeof kind)}>
              <SelectTrigger id={`${id}-kind`}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="quotes">{t('live.quotes')}</SelectItem>
                <SelectItem value="city">{t('live.weather')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {kind === 'quotes' ? (
            <fieldset className="grid gap-2 sm:grid-cols-2">
              <legend className="mb-1.5 text-sm font-medium">{t('live.which')}</legend>
              {QUOTES.map((name) => (
                <div key={name} className="flex items-center gap-2">
                  <Checkbox
                    id={`${id}-${name}`}
                    checked={quotes.includes(name)}
                    onCheckedChange={(on) =>
                      setQuotes((now) =>
                        on === true ? [...now, name] : now.filter((one) => one !== name),
                      )
                    }
                  />
                  <Label htmlFor={`${id}-${name}`} className="font-normal">
                    {t(`live.quote.${name}`)}
                  </Label>
                </div>
              ))}
            </fieldset>
          ) : (
            <>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor={`${id}-state`}>{t('live.state')}</Label>
                <Select
                  value={state}
                  onValueChange={(uf) => {
                    setState(uf);
                    setCity('');
                  }}
                >
                  <SelectTrigger id={`${id}-state`}>
                    <SelectValue placeholder={t('live.chooseState')} />
                  </SelectTrigger>
                  <SelectContent>
                    {STATES.map((uf) => (
                      <SelectItem key={uf} value={uf}>
                        {uf}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              {state !== '' && <Cities key={state} state={state} city={city} onChange={setCity} />}
            </>
          )}
          {canSave && (
            <div className="cell-block md-blocks min-h-32 rounded-lg border">
              <LiveCard title={title.trim()} ask={askLive(live)} load={dashboardsApi.live} />
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={!canSave}>
              {t('common:save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function Cities({
  state,
  city,
  onChange,
}: {
  state: string;
  city: string;
  onChange: (city: string) => void;
}) {
  const { t } = useTranslation('dash');
  const { drawing, hasFailed, retry } = useOutlines(state);
  const [search, setSearch] = useState('');
  if (hasFailed) {
    return (
      <div className="flex items-center gap-2 text-sm">
        {t('live.citiesFailed')}
        <Button type="button" size="sm" variant="outline" onClick={retry}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  if (!drawing) return <p className="text-sm text-muted-foreground">{t('live.citiesLoading')}</p>;

  const chosen = drawing.places.find((place) => place.id === city);
  const found = drawing.places.filter((place) => plain(place.name).includes(plain(search.trim())));
  return (
    <div className="flex flex-col gap-1.5">
      <p className="text-sm font-medium">
        {chosen ? t('live.cityChosen', { city: chosen.name }) : t('live.city')}
      </p>
      {/* cmdk mounts every item that it is given. */}
      <Command shouldFilter={false} label={t('live.city')} className="rounded-md border">
        <CommandInput value={search} onValueChange={setSearch} placeholder={t('live.citySearch')} />
        <CommandList className="max-h-40">
          {found.slice(0, MAX_VISIBLE).map((place) => (
            <CommandItem key={place.id} value={place.id} onSelect={() => onChange(place.id)}>
              <span className="flex-1 truncate">{place.name}</span>
              {place.id === city && <Check aria-hidden className="h-3.5 w-3.5" />}
            </CommandItem>
          ))}
          {found.length === 0 && (
            <p className="px-3 py-4 text-center text-xs text-muted-foreground">
              {t('live.cityNone')}
            </p>
          )}
        </CommandList>
      </Command>
    </div>
  );
}
