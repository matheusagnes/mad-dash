/** The dashboards that come with the product: one for each service that an account may be of. */
import { LayoutDashboard, Plug } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import {
  type Account,
  problem,
  type Service,
  useAccounts,
  useMakeDashboard,
  useServices,
} from '@/features/connectors/api';
import { updatedAt } from '@/features/connectors/state';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { toast } from '@/shared/ui/sonner';

/** How many accounts fit in one of the cards. The others are in the page of the accounts. */
const SHOWN = 4;

export function ReadyGallery() {
  const { t } = useTranslation('templates');
  const services = useServices();
  const accounts = useAccounts();
  const [search, setSearch] = useState('');
  const all = (services.data ?? []).filter(({ board }) => board);
  if (all.length === 0) return null;
  const term = search.trim().toLocaleLowerCase();
  const shown = all.filter(({ title }) => title.toLocaleLowerCase().includes(term));
  return (
    <section aria-label={t('ready.title')} className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h2 className="text-base font-semibold">{t('ready.title')}</h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('ready.hint')}</p>
        </div>
        <Input
          type="search"
          className="w-full sm:w-56"
          aria-label={t('ready.search')}
          placeholder={t('ready.search')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </header>
      {shown.length === 0 && <p className="text-sm text-muted-foreground">{t('ready.nothing')}</p>}
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {shown.map((service) => (
          <Ready
            key={service.name}
            service={service}
            accounts={(accounts.data ?? []).filter(({ connector }) => connector === service.name)}
          />
        ))}
      </ul>
    </section>
  );
}

function Ready({ service, accounts }: { service: Service; accounts: Account[] }) {
  const { t } = useTranslation(['templates', 'connectors']);
  const navigate = useNavigate();
  const make = useMakeDashboard();
  // Without rows there is nothing to draw yet.
  const usable = accounts.filter(
    (account) => account.dashboard !== null || (account.ready && updatedAt(account) !== null),
  );
  return (
    <li className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-card p-4">
      <span className="flex items-center gap-3">
        <LayoutDashboard aria-hidden className="h-5 w-5 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1">
          <span className="block truncate font-semibold">{service.title}</span>
          <span className="block text-xs text-muted-foreground">
            {t(`connectors:categories.${service.category}`)}
          </span>
        </span>
      </span>
      {usable.slice(0, SHOWN).map((account) => (
        <div key={account.ulid} className="flex items-center justify-between gap-2 text-sm">
          <span className="min-w-0">
            <span className="block truncate" title={account.name}>
              {account.name}
            </span>
            {account.customer !== null && (
              <span className="block truncate text-xs text-muted-foreground">
                {account.customer.name}
              </span>
            )}
          </span>
          {account.dashboard !== null ? (
            <Button asChild size="sm" variant="outline">
              <Link
                to={`/dashboards/${account.dashboard.ulid}`}
                aria-label={t('connectors:openDashboardOf', { name: account.name })}
              >
                {t('connectors:openDashboard')}
              </Link>
            </Button>
          ) : (
            <Button
              size="sm"
              disabled={make.isPending}
              aria-label={t('connectors:makeDashboardOf', { name: account.name })}
              onClick={() =>
                make.mutate(account.ulid, {
                  onSuccess: (made) => void navigate(`/dashboards/${made.ulid}`),
                  onError: (error) => void toast.error(problem(error, t)),
                })
              }
            >
              {t('connectors:makeDashboard')}
            </Button>
          )}
        </div>
      ))}
      <div className="mt-auto flex flex-wrap items-center gap-3 text-sm">
        <Button asChild size="sm" variant="ghost">
          <Link to="/connectors/new">
            <Plug aria-hidden className="h-4 w-4" /> {t('ready.connect')}
          </Link>
        </Button>
        {usable.length > SHOWN && (
          <Link to="/connectors" className="text-muted-foreground underline">
            {t('ready.more', { count: usable.length - SHOWN })}
          </Link>
        )}
      </div>
    </li>
  );
}
