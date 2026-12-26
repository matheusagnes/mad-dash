import { Pencil, Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { CustomerField } from '@/features/customers/CustomerField';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  SNIPPET_KINDS,
  type Snippet,
  type SnippetKind,
  useDeleteSnippet,
  useSaveSnippet,
  useSnippets,
} from './api';
import { area, choose } from './styles';

type Draft = { ulid?: string; kind: SnippetKind; name: string; text: string; customer: string };
const EMPTY: Draft = { kind: 'hashtags', name: '', text: '', customer: '' };

/** The words that repeat: hashtags, signatures and the values of each customer. */
export function SnippetsDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('posts');
  const snippets = useSnippets();
  const save = useSaveSnippet();
  const remove = useDeleteSnippet();
  const [draft, setDraft] = useState(EMPTY);
  const id = useId();
  const change = (part: Partial<Draft>) => setDraft({ ...draft, ...part });
  const edit = ({ customer, ...one }: Snippet) =>
    setDraft({ ...one, customer: customer?.ulid ?? '' });
  const failure = save.error ?? remove.error;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('snippets.title')}</DialogTitle>
          <DialogDescription>{t('snippets.hint')}</DialogDescription>
        </DialogHeader>
        {snippets.isPending && <Skeleton className="h-24 w-full" />}
        {snippets.isError && <LoadFailed retry={() => void snippets.refetch()} />}
        {snippets.data?.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('snippets.empty')}</p>
        )}
        {SNIPPET_KINDS.map((kind) => {
          const own = snippets.data?.filter((one) => one.kind === kind) ?? [];
          return (
            own.length > 0 && (
              <section key={kind}>
                <h3 className="mb-1 text-sm font-medium">{t(`snippets.kinds.${kind}`)}</h3>
                <ul className="divide-y divide-border rounded-lg border">
                  {own.map((one) => (
                    <li key={one.ulid} className="flex items-center gap-2 px-3 py-2">
                      <span className="min-w-0 flex-1 text-sm">
                        <span className="block break-words font-medium">
                          {kind === 'variable' ? `{{${one.name}}}` : one.name}
                          {one.customer && (
                            <span className="font-normal text-muted-foreground">
                              {' '}
                              · {one.customer.name}
                            </span>
                          )}
                        </span>
                        <span className="block truncate text-xs text-muted-foreground">
                          {one.text}
                        </span>
                      </span>
                      <Button
                        size="icon"
                        variant="ghost"
                        aria-label={t('snippets.edit', { name: one.name })}
                        onClick={() => edit(one)}
                      >
                        <Pencil aria-hidden className="h-4 w-4" />
                      </Button>
                      <Button
                        size="icon"
                        variant="ghost"
                        disabled={remove.isPending}
                        aria-label={t('snippets.delete', { name: one.name })}
                        onClick={() => remove.mutate(one.ulid)}
                      >
                        <Trash2 aria-hidden className="h-4 w-4" />
                      </Button>
                    </li>
                  ))}
                </ul>
              </section>
            )
          );
        })}
        <form
          className="flex flex-col gap-3 border-t pt-4"
          onSubmit={(event) => {
            event.preventDefault();
            const { customer, ...body } = draft;
            save.mutate(
              { ...body, name: draft.name.trim(), customerUlid: customer },
              { onSuccess: () => setDraft({ ...EMPTY, kind: draft.kind, customer }) },
            );
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-kind`}>{t('snippets.kind')}</Label>
              <select
                id={`${id}-kind`}
                className={choose}
                value={draft.kind}
                onChange={(event) => change({ kind: event.target.value as SnippetKind })}
              >
                {SNIPPET_KINDS.map((kind) => (
                  <option key={kind} value={kind}>
                    {t(`snippets.one.${kind}`)}
                  </option>
                ))}
              </select>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-name`}>{t('snippets.name')}</Label>
              <Input
                id={`${id}-name`}
                required
                maxLength={60}
                value={draft.name}
                onChange={(event) => change({ name: event.target.value })}
              />
            </div>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-text`}>
              {t(draft.kind === 'variable' ? 'snippets.value' : 'snippets.text')}
            </Label>
            <textarea
              id={`${id}-text`}
              required
              rows={3}
              maxLength={5000}
              className={area}
              value={draft.text}
              onChange={(event) => change({ text: event.target.value })}
            />
          </div>
          {!draft.ulid && (
            <CustomerField
              isNew
              value={draft.customer}
              onChange={(customer) => change({ customer })}
            />
          )}
          {failure !== null && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {errorText(failure, t('snippets.failed'))}
            </p>
          )}
          <div className="flex justify-end gap-2">
            {draft.ulid && (
              <Button type="button" variant="outline" onClick={() => setDraft(EMPTY)}>
                {t('common:cancel')}
              </Button>
            )}
            <Button type="submit" disabled={save.isPending}>
              {t(draft.ulid ? 'common:save' : 'snippets.add')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
