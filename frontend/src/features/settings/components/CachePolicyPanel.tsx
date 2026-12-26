/**
 * Settings › Cache — the organization-wide default every dashboard and
 * connection inherits unless it says otherwise.
 *
 * ADMIN ONLY for writing, and the gate is a read-only view rather than a hard
 * `return null` (unlike the usage panel): how long results are cached explains
 * why a number on screen is a minute old, which every member has a legitimate
 * reason to know. The API enforces the write side and answers 403, which is
 * why a failed PUT still renders the server's error.
 */
import { useTranslation } from 'react-i18next';
import { HelpHint } from '@/features/help/components/HelpHint';
import { useCurrentRole } from '@/features/organizations/queries';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useOrganizationCachePolicy, useUpdateOrganizationCachePolicy } from '../queries';
import type { CachePolicyPayload } from '../types';
import { CachePolicyForm, EffectiveBadge } from './CachePolicyForm';
import { ClearCacheButton } from './ClearCacheButton';

export function CachePolicyPanel() {
  const { t } = useTranslation('cache');
  const { can } = useCurrentRole();
  const allowed = can('settings');
  const query = useOrganizationCachePolicy();
  const update = useUpdateOrganizationCachePolicy();

  const save = (payload: CachePolicyPayload) => {
    update.mutate(payload, {
      onSuccess: () => toast.success(t('saved')),
    });
  };

  return (
    <section className="flex flex-col gap-4">
      <header>
        <div className="flex items-center gap-1.5">
          <h2 className="text-base font-semibold text-foreground">{t('organization.title')}</h2>
          {/* Why editing this level did not change that dashboard. */}
          <HelpHint concept="cacheInheritance" />
        </div>
        <p className="text-sm text-muted-foreground">{t('organization.subtitle')}</p>
      </header>

      <div className="flex flex-col gap-4 rounded-lg border border-border p-4">
        {query.isPending || query.data === undefined ? (
          <Skeleton className="h-40 w-full" />
        ) : allowed ? (
          <CachePolicyForm
            policy={query.data.policy}
            effective={query.data.effective}
            onSave={save}
            saving={update.isPending}
            error={update.error}
            hint={t('organization.hint')}
          />
        ) : (
          <>
            <EffectiveBadge
              effective={query.data.effective}
              inherited={query.data.policy === null}
            />
            <p className="text-xs text-muted-foreground">{t('organization.adminOnly')}</p>
          </>
        )}

        {allowed && <ClearCacheButton of="organization" />}

        <ul className="flex list-disc flex-col gap-1 pl-4 text-xs text-muted-foreground">
          <li>{t('organization.notes.precedence')}</li>
          <li>{t('organization.notes.scheduler')}</li>
          <li>{t('organization.notes.ceiling')}</li>
        </ul>
      </div>
    </section>
  );
}
