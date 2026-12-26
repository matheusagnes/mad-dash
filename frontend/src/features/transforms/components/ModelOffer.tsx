import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { useTableInModel } from '../queries';
import type { Named, Transform } from '../types';
import { useProblem } from './ErrorBox';

/** A table that was written from a model, which can read it now. */
export function ModelOffer({ made, model }: { made: Transform; model: Named }) {
  const { t } = useTranslation('transforms');
  const problem = useProblem();
  const use = useTableInModel();

  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-4 text-sm">
      <p className="min-w-0 flex-1 basis-64">
        {t('model.offer')}{' '}
        <Link className="underline underline-offset-4" to={`/models/${model.ulid}`}>
          {model.label}
        </Link>
        . {t('model.keeps')}
      </p>
      <Button
        size="sm"
        disabled={made.publishedAt === null || use.isPending}
        onClick={() =>
          use.start(
            made.ulid,
            () => toast.success(t('model.done')),
            (error) => toast.error(problem(error)),
          )
        }
      >
        {t('model.use')}
      </Button>
    </div>
  );
}
