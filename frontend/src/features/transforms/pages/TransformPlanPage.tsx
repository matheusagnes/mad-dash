/** /lake/transform-plans/:ulid: where the link of a plan leads, for the person who decides about it. */
import { ArrowLeft } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router';
import { Button } from '@/shared/ui/button';
import { TransformPlanCard } from '../components/TransformPlanCard';

export function TransformPlanPage() {
  const { ulid = '' } = useParams<{ ulid: string }>();
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <header className="flex flex-wrap items-start gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to="/transforms">
            <ArrowLeft aria-hidden className="h-4 w-4" />
          </Link>
        </Button>
        <div className="min-w-0 flex-1">
          <h1 className="text-xl font-semibold text-foreground">{t('plan.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('plan.subtitle')}</p>
        </div>
      </header>
      <TransformPlanCard ulid={ulid} />
    </div>
  );
}
