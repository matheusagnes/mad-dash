import { useTranslation } from 'react-i18next';
import { useLocation, useParams } from 'react-router';
import { Badge } from '@/shared/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';

/**
 * M0 placeholder page: renders the route's name (i18n key), the current
 * path and any route params. Feature milestones replace the lazy targets
 * in the router with real screens.
 */
export function RouteStub({ nameKey }: { nameKey: string }) {
  const { t } = useTranslation();
  const location = useLocation();
  const params = useParams();
  const paramEntries = Object.entries(params).filter(([key]) => key !== '*');

  return (
    <div className="mx-auto max-w-2xl">
      <Card>
        <CardHeader>
          <CardTitle>{t(nameKey)}</CardTitle>
          <CardDescription>{t('common:comingSoon')}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <code className="w-fit rounded bg-secondary px-2 py-1 font-mono text-xs text-secondary-foreground">
            {location.pathname}
          </code>
          {paramEntries.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {paramEntries.map(([key, value]) => (
                <Badge key={key} variant="secondary">
                  {key}: {value}
                </Badge>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
