import { ArrowRight, Compass, Database, LayoutDashboard, PackageOpen } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { HomeGovernanceSections } from '@/features/governance/components/HomeGovernanceSections';
import { useOnboarding } from '@/features/onboarding/queries';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';

export function HomePage() {
  const { t } = useTranslation('common');
  const { role } = useCurrentRole();
  const { external, customer } = useOpenCustomer();
  const onboarding = useOnboarding(role !== null && !external);
  const canCreate = role !== null && role !== 'viewer';
  const actions = [
    { href: '/dashboards', key: 'dashboards', icon: LayoutDashboard },
    ...(canCreate
      ? [
          { href: '/explore?new=1', key: 'analysis', icon: Compass },
          { href: '/primeiros-passos', key: 'data', icon: Database },
          { href: '/kits', key: 'kits', icon: PackageOpen },
        ]
      : external
        ? []
        : [{ href: '/explore?new=1', key: 'explore', icon: Compass }]),
  ];

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-8">
      <header>
        <h1 className="text-2xl font-bold tracking-tight">
          {external && customer ? customer.name : t('home.title')}
        </h1>
        <p className="mt-2 text-sm text-muted-foreground">
          {t(external ? 'customers:homeHint' : 'home.subtitle')}
        </p>
      </header>
      <div className="grid gap-3 md:grid-cols-2">
        {actions.map(({ href, key, icon: Icon }) => (
          <Link
            key={key}
            to={href}
            className="group flex items-start gap-3 rounded-xl border border-border bg-card p-5 transition-colors hover:border-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <Icon aria-hidden className="mt-1 h-5 w-5 shrink-0 text-primary" />
            <div>
              <span className="font-semibold">{t(`home.${key}.title`)}</span>
              <p className="mt-1 text-sm text-muted-foreground">{t(`home.${key}.description`)}</p>
            </div>
            <ArrowRight
              aria-hidden
              className="ml-auto mt-1 h-4 w-4 shrink-0 text-muted-foreground group-hover:text-primary"
            />
          </Link>
        ))}
      </div>
      {canCreate && onboarding.data?.facts.hasDashboard === false && (
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-dashed border-border p-5">
          <p className="text-sm text-muted-foreground">{t('home.firstDashboard')}</p>
          <Button asChild>
            <Link to="/primeiros-passos">{t('home.getStarted')}</Link>
          </Button>
        </div>
      )}
      <HomeGovernanceSections deduplicate />
    </div>
  );
}
