import { useTranslation } from 'react-i18next';
import { DevicesPanel } from '@/features/devices/DevicesPanel';
import { MyProgramsPanel } from '@/features/mcp/components/MyProgramsPanel';
import { MySlackPanel } from '@/features/slack/MySlackPanel';
import { SecondFactorPanel } from '@/features/second-factor/SecondFactorPanel';
import { EmailsPanel } from './EmailsPanel';
import { PasskeysPanel } from './PasskeysPanel';
import { PasswordPanel } from './PasswordPanel';
import { ProvidersPanel } from './ProvidersPanel';
import { SessionList } from './SessionList';
import { SignInsPanel } from './SignInsPanel';

/** Settings › My account: what a person decides for themselves, whatever their role. */
export function AccountPanels() {
  const { t } = useTranslation('account');
  return (
    <>
      <PasswordPanel />
      <EmailsPanel />
      <SecondFactorPanel />
      <PasskeysPanel />
      <ProvidersPanel />
      <DevicesPanel />
      <MyProgramsPanel />
      <MySlackPanel />
      <section className="flex flex-col gap-4">
        <header>
          <h3 className="text-base font-semibold">{t('sessions.title')}</h3>
          <p className="text-sm text-muted-foreground">{t('sessions.hint')}</p>
        </header>
        <SessionList of={null} />
      </section>
      <SignInsPanel />
    </>
  );
}
