/**
 * Settings › Members — the organization's people, in two stacked panels:
 * everybody who is already inside, then everybody who has been invited and
 * not yet joined.
 *
 * Both panels call admin-only endpoints; a non-admin gets 403s and the panels
 * render empty rather than half-working controls.
 */
import { useTranslation } from 'react-i18next';
import { InvitationsPanel } from '../components/InvitationsPanel';
import { MembersPanel } from '../components/MembersPanel';

export function MembersSettingsPage() {
  const { t } = useTranslation('common');

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-10 p-6">
      <header>
        <h1 className="text-xl font-bold tracking-tight text-foreground">
          {t('settings.title')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('settings.subtitle')}</p>
      </header>

      <MembersPanel />
      <InvitationsPanel />
    </div>
  );
}
