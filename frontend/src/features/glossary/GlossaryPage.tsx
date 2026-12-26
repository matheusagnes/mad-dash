/** /glossary — what the words of the organization mean. Everybody reads, editors write. */
import { BookA, Pencil, Plus, Search, Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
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
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useDeleteTerm, useGlossary, useSaveTerm, type Term } from './api';

function useFailure() {
  const { t } = useTranslation('errors');
  return (error: unknown) =>
    error instanceof ApiError
      ? t(error.code, { defaultValue: error.message })
      : t('http.unexpected');
}

function TermForm({ term, onDone }: { term: Term | null; onDone: () => void }) {
  const { t } = useTranslation('glossary');
  const id = useId();
  const failure = useFailure();
  const save = useSaveTerm();
  const [name, setName] = useState(term?.name ?? '');
  const [definition, setDefinition] = useState(term?.definition ?? '');
  const taken = save.error instanceof ApiError && save.error.details?.name !== undefined;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(
          { ulid: term?.ulid, name: name.trim(), definition: definition.trim() },
          {
            onSuccess: () => {
              toast.success(t('saved'));
              onDone();
            },
          },
        );
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-name`}>{t('name')}</Label>
        <Input
          id={`${id}-name`}
          autoFocus
          maxLength={80}
          value={name}
          placeholder={t('namePlaceholder')}
          onChange={(event) => setName(event.target.value)}
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-definition`}>{t('definition')}</Label>
        <textarea
          id={`${id}-definition`}
          rows={5}
          maxLength={2000}
          value={definition}
          placeholder={t('definitionPlaceholder')}
          onChange={(event) => setDefinition(event.target.value)}
          className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        />
      </div>
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {taken ? t('taken') : failure(save.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('common:cancel')}
        </Button>
        <Button type="submit" disabled={!name.trim() || !definition.trim() || save.isPending}>
          {t('common:save')}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function GlossaryPage() {
  const { t, i18n } = useTranslation('glossary');
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const failure = useFailure();
  const query = useGlossary();
  const remove = useDeleteTerm();
  const [search, setSearch] = useState('');
  /** `null` is a new one. */
  const [editing, setEditing] = useState<Term | null>();

  const wanted = search.trim().toLocaleLowerCase(i18n.language);
  const terms = (query.data ?? []).filter(({ name, definition }) =>
    `${name} ${definition}`.toLocaleLowerCase(i18n.language).includes(wanted),
  );
  const add = canEdit && (
    <Button onClick={() => setEditing(null)}>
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
        {query.data && query.data.length > 0 && add}
      </header>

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
        <EmptyState
          icon={BookA}
          title={t('empty')}
          description={t(canEdit ? 'emptyHint' : 'emptyReader')}
          action={add || undefined}
        />
      )}
      {query.data && query.data.length > 0 && (
        <>
          <label className="flex items-center gap-2">
            <Search aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span className="sr-only">{t('search')}</span>
            <Input
              value={search}
              placeholder={t('search')}
              onChange={(event) => setSearch(event.target.value)}
            />
          </label>
          {terms.length === 0 && (
            <p role="status" className="text-sm text-muted-foreground">
              {t('noMatches')}
            </p>
          )}
          <dl className="divide-y divide-border rounded-lg border border-border empty:hidden">
            {terms.map((term) => (
              <div key={term.ulid} className="flex items-start gap-3 p-4">
                <div className="min-w-0 flex-1">
                  <dt className="break-words font-medium">{term.name}</dt>
                  <dd className="mt-1 whitespace-pre-line break-words text-sm text-muted-foreground">
                    {term.definition}
                  </dd>
                </div>
                {canEdit && (
                  <div className="flex shrink-0">
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t('edit', { name: term.name })}
                      onClick={() => setEditing(term)}
                    >
                      <Pencil aria-hidden className="h-4 w-4" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t('remove', { name: term.name })}
                      disabled={remove.isPending}
                      onClick={() =>
                        remove.mutate(term.ulid, {
                          onSuccess: () => toast.success(t('removed', { name: term.name })),
                          onError: (error) => toast.error(failure(error)),
                        })
                      }
                    >
                      <Trash2 aria-hidden className="h-4 w-4" />
                    </Button>
                  </div>
                )}
              </div>
            ))}
          </dl>
        </>
      )}

      <Dialog
        open={editing !== undefined}
        onOpenChange={(open) => {
          if (!open) setEditing(undefined);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t(editing ? 'editTitle' : 'add')}</DialogTitle>
            <DialogDescription>{t('formHint')}</DialogDescription>
          </DialogHeader>
          {editing !== undefined && (
            <TermForm term={editing} onDone={() => setEditing(undefined)} />
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
