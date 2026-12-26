/** Chooses the dashboards of the TV mode, and gives its address. */
import { Copy } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useDashboardList } from '@/features/dashboards/queries';
import type { DashboardSummary } from '@/features/dashboards/types';
import { errorText } from '@/lib/error-text';
import { useCopy } from '@/lib/clipboard';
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
import { REFRESHES, TURNS, tvAddress } from './tv';

type Shown = Pick<DashboardSummary, 'ulid' | 'name'>;

const SELECT =
  'h-9 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function TvDialog({ first, onClose }: { first: Shown; onClose: () => void }) {
  const { t } = useTranslation('tv');
  const navigate = useNavigate();
  const [search, setSearch] = useState('');
  const [chosen, setChosen] = useState<Shown[]>([first]);
  const [turnS, setTurnS] = useState(60);
  const [refreshS, setRefreshS] = useState(300);
  const [theme, setTheme] = useState('');
  const list = useDashboardList(search);
  const { copied, copy } = useCopy();
  const address = tvAddress({ dashboards: chosen.map(({ ulid }) => ulid), turnS, refreshS }, theme);

  // The chosen ones come first, in the order that they are shown.
  const others = (list.data?.items ?? []).filter(
    ({ ulid }) => !chosen.some((one) => one.ulid === ulid),
  );
  const row = (one: Shown, order: number) => (
    <label key={one.ulid} className="flex min-h-9 cursor-pointer items-center gap-2 px-3 text-sm">
      <input
        type="checkbox"
        className="accent-primary"
        checked={order > 0}
        onChange={() =>
          setChosen(order > 0 ? chosen.filter(({ ulid }) => ulid !== one.ulid) : [...chosen, one])
        }
      />
      <span className="min-w-0 flex-1 truncate">{one.name}</span>
      {order > 0 && <span className="text-xs text-muted-foreground">{order}</span>}
    </label>
  );
  const say = (seconds: number) =>
    seconds < 60
      ? t('seconds', { count: seconds })
      : seconds < 3600
        ? t('minutes', { count: seconds / 60 })
        : t('hours', { count: seconds / 3600 });

  const start = () => {
    // It has to come from a click, so not from the page that opens.
    document.documentElement.requestFullscreen?.().catch(() => undefined);
    void navigate(address);
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>{t('description')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-2">
          <Input
            type="search"
            aria-label={t('search')}
            placeholder={t('search')}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
          <div
            role="group"
            aria-label={t('dashboards')}
            className="max-h-56 overflow-y-auto rounded-md border py-1"
          >
            {chosen.map((one, i) => row(one, i + 1))}
            {others.map((one) => row(one, 0))}
            {list.isError && (
              <p role="alert" className="px-3 py-2 text-sm text-destructive">
                {errorText(list.error)}
              </p>
            )}
          </div>
        </div>
        <div className="grid gap-3 sm:grid-cols-3">
          <label className="flex flex-col gap-1 text-sm">
            {t('turn')}
            <select
              className={SELECT}
              value={turnS}
              onChange={(event) => setTurnS(Number(event.target.value))}
            >
              {TURNS.map((seconds) => (
                <option key={seconds} value={seconds}>
                  {say(seconds)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1 text-sm">
            {t('refresh')}
            <select
              className={SELECT}
              value={refreshS}
              onChange={(event) => setRefreshS(Number(event.target.value))}
            >
              {REFRESHES.map((seconds) => (
                <option key={seconds} value={seconds}>
                  {say(seconds)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1 text-sm">
            {t('colors')}
            <select
              className={SELECT}
              value={theme}
              onChange={(event) => setTheme(event.target.value)}
            >
              <option value="">{t('colorsOfDevice')}</option>
              <option value="light">{t('light')}</option>
              <option value="dark">{t('dark')}</option>
            </select>
          </label>
        </div>
        <p className="text-xs text-muted-foreground">{t('session')}</p>
        <DialogFooter className="gap-2">
          <Button
            variant="outline"
            disabled={chosen.length === 0}
            onClick={() => void copy(window.location.origin + address)}
          >
            <Copy aria-hidden className="h-4 w-4" /> {t(copied ? 'copied' : 'copy')}
          </Button>
          <Button disabled={chosen.length === 0} onClick={start}>
            {t('start')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
