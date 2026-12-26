import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';

export function LoadFailed({ retry }: { retry: () => void }) {
  const { t } = useTranslation('account');
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3 rounded-lg border p-4 text-sm">
      {t('failed')}
      <Button size="sm" variant="outline" onClick={retry}>
        {t('common:retry')}
      </Button>
    </div>
  );
}
