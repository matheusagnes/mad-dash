import { Loader2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  useForgetRepository,
  useProposeContent,
  useRepository,
  useSaveRepository,
  type Repository,
} from './api';
import { problemOf } from './problem';
import { ReviewContent } from './ReviewContent';

/** The repository of the organization: read from one branch, and proposals in others. */
export function RepositoryBlock() {
  const { t, i18n } = useTranslation('contentCode');
  const query = useRepository();
  const forget = useForgetRepository();
  const [editing, setEditing] = useState(false);

  if (query.isPending) return <Skeleton className="h-24 w-full" />;
  if (query.isError) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        {t('repositoryFailed')}
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  const repository = query.data;
  if (repository === null || editing) {
    return (
      <RepositoryForm
        repository={repository}
        onSaved={() => setEditing(false)}
        onCancel={repository === null ? undefined : () => setEditing(false)}
      />
    );
  }

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 text-sm">
          <p className="break-all font-medium">{repository.url}</p>
          <p className="text-xs text-muted-foreground">
            {t('reads', {
              branch: repository.branch,
              folder: repository.folder === '' ? '/' : repository.folder,
            })}
          </p>
          <p className="text-xs text-muted-foreground">
            {repository.appliedCommit === null || repository.appliedAt === null
              ? t('neverApplied')
              : t('lastApplied', {
                  commit: repository.appliedCommit.slice(0, 8),
                  at: when(repository.appliedAt, i18n.language),
                })}
          </p>
        </div>
        <div className="flex gap-2">
          <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
            {t('common:edit')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={forget.isPending}
            onClick={() => forget.mutate()}
          >
            {t('forget')}
          </Button>
        </div>
      </div>
      {forget.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(forget.error, t)}
        </p>
      )}
      <div className="flex flex-col gap-3">
        <h4 className="text-sm font-medium">{t('pullTitle')}</h4>
        <ReviewContent origin="repository" onDone={() => void query.refetch()} />
      </div>
      <Proposal />
    </div>
  );
}

function RepositoryForm({
  repository,
  onSaved,
  onCancel,
}: {
  repository: Repository | null;
  onSaved: () => void;
  onCancel?: () => void;
}) {
  const { t } = useTranslation('contentCode');
  const save = useSaveRepository();
  const id = useId();
  const [url, setURL] = useState(repository?.url ?? '');
  const [branch, setBranch] = useState(repository?.branch ?? 'main');
  const [folder, setFolder] = useState(repository?.folder ?? '');
  const [username, setUsername] = useState(repository?.username ?? '');
  const [token, setToken] = useState('');
  const incomplete = url.trim() === '' || branch.trim() === '';

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (incomplete || save.isPending) return;
        save.mutate(
          {
            url: url.trim(),
            branch: branch.trim(),
            folder: folder.trim().replace(/^\/+|\/+$/g, ''),
            username: username.trim(),
            ...(token === '' ? {} : { token }),
          },
          { onSuccess: onSaved },
        );
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-url`}>{t('url')}</Label>
        <Input
          id={`${id}-url`}
          type="url"
          required
          maxLength={2048}
          autoComplete="off"
          placeholder="https://git.example.com/team/content.git"
          value={url}
          onChange={(event) => setURL(event.target.value)}
        />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-branch`}>{t('branch')}</Label>
          <Input
            id={`${id}-branch`}
            required
            maxLength={200}
            aria-describedby={`${id}-branch-hint`}
            value={branch}
            onChange={(event) => setBranch(event.target.value)}
          />
          <p id={`${id}-branch-hint`} className="text-xs text-muted-foreground">
            {t('branchHint')}
          </p>
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-folder`}>{t('folder')}</Label>
          <Input
            id={`${id}-folder`}
            maxLength={200}
            aria-describedby={`${id}-folder-hint`}
            value={folder}
            onChange={(event) => setFolder(event.target.value)}
          />
          <p id={`${id}-folder-hint`} className="text-xs text-muted-foreground">
            {t('folderHint')}
          </p>
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-username`}>{t('username')}</Label>
          <Input
            id={`${id}-username`}
            maxLength={255}
            autoComplete="off"
            aria-describedby={`${id}-username-hint`}
            value={username}
            onChange={(event) => setUsername(event.target.value)}
          />
          <p id={`${id}-username-hint`} className="text-xs text-muted-foreground">
            {t('usernameHint')}
          </p>
        </div>
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-token`}>{t('token')}</Label>
          <Input
            id={`${id}-token`}
            type="password"
            maxLength={2000}
            autoComplete="new-password"
            aria-describedby={`${id}-token-hint`}
            value={token}
            onChange={(event) => setToken(event.target.value)}
          />
          <p id={`${id}-token-hint`} className="text-xs text-muted-foreground">
            {t(repository?.hasToken === true ? 'tokenKept' : 'tokenHint')}
          </p>
        </div>
      </div>
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(save.error, t)}
        </p>
      )}
      <div className="flex gap-2">
        <Button type="submit" size="sm" disabled={incomplete || save.isPending}>
          {save.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
          {t('connect')}
        </Button>
        {onCancel !== undefined && (
          <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
            {t('common:cancel')}
          </Button>
        )}
      </div>
    </form>
  );
}

function Proposal() {
  const { t } = useTranslation('contentCode');
  const propose = useProposeContent();
  const id = useId();
  const [message, setMessage] = useState('');

  return (
    <form
      className="flex flex-col gap-2 border-t border-border pt-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (message.trim() === '' || propose.isPending) return;
        propose.mutate(message.trim(), { onSuccess: () => setMessage('') });
      }}
    >
      <h4 className="text-sm font-medium">{t('proposeTitle')}</h4>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t('proposeHint')}
      </p>
      <Label htmlFor={id} className="mt-2">
        {t('message')}
      </Label>
      <div className="flex flex-wrap gap-2">
        <Input
          id={id}
          className="min-w-0 flex-1 basis-60"
          maxLength={500}
          aria-describedby={`${id}-hint`}
          value={message}
          onChange={(event) => setMessage(event.target.value)}
        />
        <Button
          type="submit"
          variant="outline"
          disabled={message.trim() === '' || propose.isPending}
        >
          {propose.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
          {t('propose')}
        </Button>
      </div>
      {propose.isSuccess && (
        <p role="status" className="break-words text-sm">
          {t('proposed', { count: propose.data.files, branch: propose.data.branch })}
        </p>
      )}
      {propose.isError && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(propose.error, t)}
        </p>
      )}
    </form>
  );
}
