import { useTranslation } from 'react-i18next';
import { AppForm } from '@/features/connectors/AppDialog';
import { useApps, useForgetApp, useSaveApp } from './api';

/** Where an administrator registers the app that publishes, which is not the one that reads. */
export function PostAppDialog({ app, onClose }: { app: string; onClose: () => void }) {
  const { t } = useTranslation('posts');
  return (
    <AppForm
      app={app}
      name={t(`apps.${app}.name`)}
      steps={t(`apps.${app}.steps`, { returnObjects: true, defaultValue: [] })}
      apps={useApps(true)}
      save={useSaveApp()}
      forget={useForgetApp()}
      onClose={onClose}
    />
  );
}
