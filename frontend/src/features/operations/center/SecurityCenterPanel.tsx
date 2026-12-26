import { CircleAlert, CircleDashed, ShieldCheck } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useSecurityChecks, type SecurityCheck } from './api';
import { Listed, SubjectLink } from './parts';

const ORDER = { open: 0, off: 1, guarded: 2 } as const;
const ICONS = { open: CircleAlert, off: CircleDashed, guarded: ShieldCheck } as const;
const COLORS = { open: 'text-destructive', off: 'text-amber-600', guarded: 'text-emerald-600' };

/** Where each protection is turned on. The ones of the server have no page. */
const PLACES: Record<string, string> = {
  admins_without_second_factor: '/settings/team',
  idle_members: '/settings/team',
  second_owner: '/settings/team',
  keys_without_limits: '/settings/api-keys',
  keys_without_end: '/settings/api-keys',
  keys_not_used: '/settings/api-keys',
  systems_open_studio: '/settings/own-systems',
  reports_to_strangers: '/operations/content?view=deliveries',
};

/** Settings › Security: what is open, and which protections nobody turned on. */
export function SecurityCenterPanel() {
  const { t } = useTranslation('operations');
  const query = useSecurityChecks(true);
  const checks = [...(query.data ?? [])].sort((a, b) => ORDER[a.risk] - ORDER[b.risk]);
  const waiting = checks.filter((one) => one.risk !== 'guarded').length;

  const line = (one: SecurityCheck) => {
    const Icon = ICONS[one.risk];
    return (
      <li key={one.code} className="flex items-start gap-3 px-4 py-3">
        <Icon aria-hidden className={`mt-0.5 h-4 w-4 shrink-0 ${COLORS[one.risk]}`} />
        <div className="min-w-0 flex-1 text-sm">
          <p className="flex flex-wrap items-baseline justify-between gap-2">
            <span className="font-medium">{t(`security.checks.${one.code}.title`)}</span>
            <span className="text-xs text-muted-foreground">
              {one.risk === 'open' && one.count > 0
                ? t('security.count', { count: one.count })
                : t(`security.risks.${one.risk}`)}
            </span>
          </p>
          {one.risk !== 'guarded' && (
            <>
              <p className="mt-1 text-xs text-muted-foreground">
                {t(`security.checks.${one.code}.help`)}{' '}
                {PLACES[one.code] && (
                  <Link to={PLACES[one.code]} className="text-primary underline underline-offset-4">
                    {t('security.review')}
                  </Link>
                )}
              </p>
              {one.subjects.length > 0 && (
                <ul className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs">
                  {one.subjects.map((subject) => (
                    <li key={subject.kind + subject.ulid}>
                      <SubjectLink of={subject} />
                    </li>
                  ))}
                  {one.count > one.subjects.length && (
                    <li className="text-muted-foreground">
                      {t('security.more', { count: one.count - one.subjects.length })}
                    </li>
                  )}
                </ul>
              )}
            </>
          )}
        </div>
      </li>
    );
  };

  return (
    <section aria-labelledby="security-center" className="flex flex-col gap-3">
      <div>
        <h3 id="security-center" className="text-base font-semibold">
          {t('security.title')}
        </h3>
        <p className="max-w-3xl text-sm text-muted-foreground">
          {query.isSuccess && waiting === 0 ? t('security.allGood') : t('security.subtitle')}
        </p>
      </div>
      <Listed query={query} count={checks.length} empty={t('security.allGood')}>
        {checks.map(line)}
      </Listed>
    </section>
  );
}
