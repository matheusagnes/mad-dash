import type { UseQueryResult } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { useOnboardingIntent } from '../queries';
import type { OnboardingIntent, OnboardingSnapshot } from '../types';

export function IntentChoice({
  snapshot,
  starting,
}: {
  snapshot: UseQueryResult<OnboardingSnapshot>;
  starting: boolean;
}) {
  const { t } = useTranslation('onboarding');
  const save = useOnboardingIntent();
  const { role } = useCurrentRole();
  const intent = snapshot.data?.intent ?? null;
  const selected = save.isPending ? save.variables : intent;
  const canCreate = role === 'owner' || role === 'admin' || role === 'editor';

  if (snapshot.isError) {
    return (
      <p role="alert">
        {t('intent.loadError')}{' '}
        <Button variant="link" onClick={() => void snapshot.refetch()}>
          {t('common:retry')}
        </Button>
      </p>
    );
  }
  if (!snapshot.data) return <p role="status">{t('intent.loading')}</p>;

  return (
    <section
      aria-labelledby="onboarding-intent-title"
      className="space-y-3 rounded-xl border bg-card p-4"
    >
      <fieldset disabled={save.isPending || starting} className="space-y-3">
        <legend id="onboarding-intent-title" className="text-sm font-semibold">
          {t('intent.title')}
        </legend>
        <p id="onboarding-intent-hint" className="text-sm text-foreground">
          {t('intent.hint')}
        </p>
        <div className="grid gap-2 sm:grid-cols-2">
          {(['business', 'embed'] as const).map((choice: OnboardingIntent) => (
            <label
              key={choice}
              className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg border p-3 text-sm has-[:checked]:border-primary has-[:checked]:bg-secondary has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring"
            >
              <input
                type="radio"
                name="onboarding-intent"
                value={choice}
                checked={selected === choice}
                aria-describedby="onboarding-intent-hint"
                onChange={() => save.mutate(choice)}
              />
              {t(`intent.${choice}`)}
            </label>
          ))}
        </div>
        {intent && (
          <Button variant="ghost" size="sm" onClick={() => save.mutate(null)}>
            {t('intent.clear')}
          </Button>
        )}
      </fieldset>
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {t('intent.error')}
        </p>
      )}
      <p role="status" className="text-sm">
        {save.isPending ? t('intent.saving') : save.isSuccess ? t('intent.saved') : ''}
      </p>
      {intent && (
        <div className="space-y-2 border-t pt-3">
          <h2 className="text-sm font-semibold">{t(`intent.${intent}Title`)}</h2>
          <p className="text-sm text-foreground">{t(`intent.${intent}Body`)}</p>
          {canCreate ? (
            <Button
              asChild
              variant="outline"
              className="h-auto min-h-11 whitespace-normal text-center"
            >
              <Link to={intent === 'business' ? '/kits' : '/settings/integrations'}>
                {t(`intent.${intent}Action`)}
              </Link>
            </Button>
          ) : (
            role !== null && <p className="text-sm text-muted-foreground">{t('intent.access')}</p>
          )}
        </div>
      )}
    </section>
  );
}
