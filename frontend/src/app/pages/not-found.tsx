import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';

export function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <div className="flex h-full flex-col items-center justify-center gap-4 text-center">
      <span className="font-mono text-6xl font-bold text-primary/30">
        {t('common:notFound.title')}
      </span>
      <p className="text-sm text-muted-foreground">{t('common:notFound.description')}</p>
      <Button asChild>
        <Link to="/dashboards">{t('common:notFound.action')}</Link>
      </Button>
    </div>
  );
}
