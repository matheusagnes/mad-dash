/**
 * Create / edit one SQL snippet.
 *
 * The form state lives in {@link SnippetForm}, which Radix unmounts with the
 * dialog: every open therefore starts from the current values without a reset
 * effect, and a cancelled edit never leaks into the next one.
 *
 * Creating is always seeded from the editor SELECTION — the body is shown
 * read-only-ish (an editable textarea, but the point is confirmation, not
 * authoring: the Monaco pane is where SQL gets written).
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CollectionPicker } from '@/features/collections/components/CollectionPicker';
import { openingOf, OpensNotice } from '@/features/collections/components/OpensNotice';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useCreateSnippet, useUpdateSnippet } from '../queries';
import type { SnippetParam, SqlSnippet } from '../types';
import { SnippetParams, paramsOf } from './SnippetParams';

const NAME_MAX = 80;
const SQL_MAX = 20000;

function SnippetForm({
  snippet,
  initialSql,
  onDone,
}: {
  snippet: SqlSnippet | null;
  initialSql: string;
  onDone: () => void;
}) {
  const { t } = useTranslation('sql');
  const { t: tCommon } = useTranslation('common');
  const createMutation = useCreateSnippet();
  const updateMutation = useUpdateSnippet();

  const [name, setName] = useState(snippet?.name ?? '');
  const [description, setDescription] = useState(snippet?.description ?? '');
  const [folder, setFolder] = useState<string | null>(snippet?.collection?.ulid ?? null);
  const opens = openingOf(updateMutation.error);
  const [sql, setSql] = useState(snippet?.sql ?? initialSql);
  const [declared, setDeclared] = useState<SnippetParam[]>(snippet?.params ?? []);
  const params = paramsOf(sql, declared);

  const pending = createMutation.isPending || updateMutation.isPending;
  const trimmedName = name.trim();
  const trimmedSql = sql.trim();
  const canSubmit = trimmedName !== '' && trimmedSql !== '' && !pending;

  const submit = () => {
    if (!canSubmit) return;

    const payload = {
      name: trimmedName,
      description: description.trim() === '' ? null : description.trim(),
      collectionUlid: folder,
      sql,
      params,
    };
    // The server's own message is the useful one here (a duplicate name is
    // the common failure), so it is surfaced verbatim when present.
    const onError = (error: unknown) =>
      openingOf(error) === null && toast.error(errorText(error, t('snippets.failed')));

    if (snippet) {
      updateMutation.mutate(
        { ulid: snippet.ulid, ...payload, ...(opens ? { confirmAccess: true } : {}) },
        {
          onSuccess: () => {
            toast.success(t('snippets.updated'));
            onDone();
          },
          onError,
        },
      );
      return;
    }

    createMutation.mutate(payload, {
      onSuccess: () => {
        toast.success(t('snippets.created'));
        onDone();
      },
      onError,
    });
  };

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="snippet-name">{t('snippets.dialog.name')}</Label>
        <Input
          id="snippet-name"
          autoFocus
          maxLength={NAME_MAX}
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder={t('snippets.dialog.namePlaceholder')}
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="snippet-description">{t('snippets.dialog.descriptionLabel')}</Label>
        <Input
          id="snippet-description"
          maxLength={2000}
          value={description}
          onChange={(event) => setDescription(event.target.value)}
          placeholder={t('snippets.dialog.descriptionPlaceholder')}
        />
      </div>

      <div role="group" aria-labelledby="snippet-folder" className="flex flex-col gap-1.5">
        <p id="snippet-folder" className="text-sm font-medium">
          {t('snippets.dialog.folder')}
        </p>
        <CollectionPicker
          value={folder}
          onChange={(next) => {
            setFolder(next);
            // The yes was to another folder.
            updateMutation.reset();
          }}
        />
        <p id="snippet-folder-hint" className="text-xs text-muted-foreground">
          {t('snippets.dialog.folderHint')}
        </p>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="snippet-sql">{t('snippets.dialog.sql')}</Label>
        <textarea
          id="snippet-sql"
          rows={6}
          maxLength={SQL_MAX}
          value={sql}
          onChange={(event) => setSql(event.target.value)}
          className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs outline-none focus-visible:ring-1 focus-visible:ring-ring"
        />
      </div>
      <SnippetParams params={params} onChange={setDeclared} />

      {opens && <OpensNotice opens={opens} />}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {tCommon('cancel')}
        </Button>
        <Button type="submit" disabled={!canSubmit}>
          {opens ? tCommon('collections.moveAnyway') : tCommon('save')}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function SnippetDialog({
  open,
  onOpenChange,
  snippet = null,
  initialSql = '',
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Present = edit that snippet; absent = create one from `initialSql`. */
  snippet?: SqlSnippet | null;
  /** The editor selection the new snippet is seeded from. */
  initialSql?: string;
}) {
  const { t } = useTranslation('sql');

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>
            {snippet ? t('snippets.dialog.editTitle') : t('snippets.dialog.createTitle')}
          </DialogTitle>
          <DialogDescription>{t('snippets.dialog.description')}</DialogDescription>
        </DialogHeader>

        <SnippetForm
          key={snippet?.ulid ?? 'new'}
          snippet={snippet}
          initialSql={initialSql}
          onDone={() => onOpenChange(false)}
        />
      </DialogContent>
    </Dialog>
  );
}
