import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';

export function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <div className="flex h-full flex-col items-center justify-center gap-4 text-center">
      <p className="font-mono text-6xl font-bold text-primary">{t('common:notFound.title')}</p>
      <h1 className="text-sm text-muted-foreground">{t('common:notFound.description')}</h1>
      <Button asChild>
        <Link to="/dashboards">{t('common:notFound.action')}</Link>
      </Button>
    </div>
  );
}
