/** /metas — what the organization wants of its numbers. Everybody reads, editors write. */
import { Plus, Target } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { useGoals } from './api';
import { GoalForm } from './GoalForm';
import { GoalNow, whoseOf } from './GoalNow';

export function GoalsPage() {
  const { t } = useTranslation('goals');
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const navigate = useNavigate();
  const query = useGoals();
  const [isAdding, setIsAdding] = useState(false);
  const goals = query.data ?? [];
  const add = canEdit && (
    <Button onClick={() => setIsAdding(true)}>
      <Plus aria-hidden className="h-4 w-4" />
      {t('add')}
    </Button>
  );

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-semibold">{t('nav')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('description')}</p>
        </div>
        {goals.length > 0 && add}
      </header>

      {query.isPending && <Skeleton className="h-40 w-full" />}
      {query.isError && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{errorText(query.error)}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.isSuccess && goals.length === 0 && (
        <EmptyState
          icon={Target}
          title={t('empty')}
          description={t(canEdit ? 'emptyHint' : 'emptyReader')}
          action={add || undefined}
        />
      )}
      {goals.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {goals.map((goal) => (
            <li key={goal.ulid}>
              <Link
                to={`/metas/${goal.ulid}`}
                className="flex items-center justify-between gap-3 px-4 pb-2 pt-4 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <span className="min-w-0">
                  <span className="block break-words font-medium">{goal.name}</span>
                  <span className="mt-0.5 block break-words text-sm text-muted-foreground">
                    {goal.dataset.name} · {goal.metricLabel}
                    {goal.by && ` · ${whoseOf(goal, t)}`}
                  </span>
                </span>
                <Badge variant="outline" className="shrink-0">
                  {t(`kinds.${goal.kind}`)}
                </Badge>
              </Link>
              <div className="px-4 pb-4">
                <GoalNow goal={goal} />
              </div>
            </li>
          ))}
        </ul>
      )}

      <Dialog open={isAdding} onOpenChange={setIsAdding}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('add')}</DialogTitle>
            <DialogDescription>{t('formHint')}</DialogDescription>
          </DialogHeader>
          <GoalForm
            onCancel={() => setIsAdding(false)}
            onDone={({ ulid }) => void navigate(`/metas/${ulid}`)}
          />
        </DialogContent>
      </Dialog>
    </div>
  );
}
