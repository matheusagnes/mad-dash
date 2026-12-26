import { Waypoints } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';

/** In the place of the wells, for a question that only Explore edits. */
export function StepsNotice({ widgetUlid }: { widgetUlid: string | null }) {
  const { t } = useTranslation('builder');
  return (
    <div className="flex flex-col items-start gap-3 rounded-md border border-border bg-muted/40 p-4 text-sm">
      <p className="flex items-center gap-2 font-medium">
        <Waypoints aria-hidden className="h-4 w-4" />
        {t('steps.title')}
      </p>
      <p className="text-muted-foreground">{t('steps.description')}</p>
      <Button asChild size="sm" variant="outline">
        <Link to={widgetUlid ? `/explore?widget=${widgetUlid}` : '/explore'}>
          {t('steps.edit')}
        </Link>
      </Button>
    </div>
  );
}
