/** /studies — the researches and presentations that the assistant made for this person. */
import { FileSearch, Loader2, Presentation, Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { EmptyState } from '@/shared/ui/empty-state';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { isWorking, type StudySummary } from './api';
import { useCreateStudy, useDeleteStudy, useFailure, useStudies } from './queries';

export function StudiesPage() {
  const { t } = useTranslation('studies');
  const query = useStudies();
  const failure = useFailure();
  const [removing, setRemoving] = useState<StudySummary | null>(null);

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <header>
        <h1 className="text-xl font-semibold">{t('nav')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('description')}</p>
      </header>
      <Ask />
      {query.isPending && <Skeleton className="h-40 w-full" />}
      {query.isError && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{failure(query.error)}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.data?.length === 0 && (
        <EmptyState icon={FileSearch} title={t('empty')} description={t('emptyHint')} />
      )}
      {query.data && query.data.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {query.data.map((study) => (
            <Row key={study.ulid} study={study} onRemove={() => setRemoving(study)} />
          ))}
        </ul>
      )}
      {removing && <Remove study={removing} onDone={() => setRemoving(null)} />}
    </div>
  );
}

function Ask() {
  const { t, i18n } = useTranslation('studies');
  const id = useId();
  const navigate = useNavigate();
  const failure = useFailure();
  const create = useCreateStudy();
  const [question, setQuestion] = useState('');

  return (
    <form
      className="flex flex-col gap-2 rounded-lg border border-border p-4"
      onSubmit={(event) => {
        event.preventDefault();
        create.mutate(
          { question: question.trim(), locale: i18n.language },
          { onSuccess: ({ ulid }) => void navigate(`/studies/${ulid}`) },
        );
      }}
    >
      <Label htmlFor={id}>{t('ask.label')}</Label>
      <textarea
        id={id}
        rows={3}
        maxLength={2000}
        value={question}
        placeholder={t('ask.placeholder')}
        aria-describedby={`${id}-hint`}
        onChange={(event) => setQuestion(event.target.value)}
        className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      />
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t('ask.hint')}
      </p>
      {create.isError && (
        <p role="alert" className="text-sm text-destructive">
          {failure(create.error)}
        </p>
      )}
      <Button type="submit" className="self-start" disabled={!question.trim() || create.isPending}>
        {create.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
        {t('ask.start')}
      </Button>
    </form>
  );
}

function Row({ study, onRemove }: { study: StudySummary; onRemove: () => void }) {
  const { t, i18n } = useTranslation('studies');
  const Icon = study.kind === 'research' ? FileSearch : Presentation;
  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <Icon aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1">
        <Link
          to={`/studies/${study.ulid}`}
          className="line-clamp-2 break-words text-sm font-medium hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {study.title}
        </Link>
        <p className="mt-0.5 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
          <span>{t(`kind.${study.kind}`)}</span>
          <span>{new Date(study.createdAt).toLocaleString(i18n.language)}</span>
          <span className="inline-flex items-center gap-1">
            {isWorking(study) && <Loader2 aria-hidden className="h-3 w-3 animate-spin" />}
            {t(study.stopping ? 'status.stopping' : `status.${study.status}`)}
          </span>
        </p>
      </div>
      <Button
        variant="ghost"
        size="icon"
        aria-label={t('remove.of', { title: study.title })}
        onClick={onRemove}
      >
        <Trash2 aria-hidden className="h-4 w-4" />
      </Button>
    </li>
  );
}

function Remove({ study, onDone }: { study: StudySummary; onDone: () => void }) {
  const { t } = useTranslation('studies');
  const failure = useFailure();
  const remove = useDeleteStudy();
  return (
    <Dialog open onOpenChange={(open) => !open && onDone()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('remove.title')}</DialogTitle>
          <DialogDescription>{t('remove.description', { title: study.title })}</DialogDescription>
        </DialogHeader>
        {remove.isError && (
          <p role="alert" className="text-sm text-destructive">
            {failure(remove.error)}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onDone}>
            {t('common:cancel')}
          </Button>
          <Button
            variant="destructive"
            disabled={remove.isPending}
            onClick={() => remove.mutate(study.ulid, { onSuccess: onDone })}
          >
            {t('common:delete')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
