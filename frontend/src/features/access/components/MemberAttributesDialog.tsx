import { useState } from 'react';
import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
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
import { Skeleton } from '@/shared/ui/skeleton';
import {
  useAttributeNames,
  useMemberAttributes,
  useSaveMemberAttributes,
  type MemberAttribute,
} from '../attributes';

interface Member {
  ulid: string;
  name: string;
}
interface Draft {
  key: string;
  name: string;
  text: string;
}

const NAME = /^[a-z][a-z0-9_]{0,63}$/;
const lines = (text: string) =>
  text
    .split(/\r?\n/)
    .map((value) => value.trim())
    .filter(Boolean);

/** What the organization knows about one member, for the rules about which rows they read. */
export function MemberAttributesDialog({
  member,
  onClose,
}: {
  member: Member | null;
  onClose: () => void;
}) {
  const { t } = useTranslation('settings');
  return (
    <Dialog open={member !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[85vh] flex-col overflow-hidden sm:max-w-xl">
        <DialogHeader className="shrink-0">
          <DialogTitle className="pr-8">
            {t('attributes.title', { name: member?.name ?? '' })}
          </DialogTitle>
          <DialogDescription>{t('attributes.hint')}</DialogDescription>
        </DialogHeader>
        {member && <MemberAttributes member={member} onClose={onClose} />}
      </DialogContent>
    </Dialog>
  );
}

function MemberAttributes({ member, onClose }: { member: Member; onClose: () => void }) {
  const { t } = useTranslation('settings');
  const query = useMemberAttributes(member.ulid);
  if (query.isPending) return <Skeleton className="h-32" />;
  if (query.isError)
    return (
      <div role="alert" className="space-y-2 text-sm">
        <p>{t('attributes.loadError')}</p>
        <Button variant="outline" onClick={() => void query.refetch()}>
          {t('rowPolicy.retry')}
        </Button>
      </div>
    );
  // The form keeps what is being written, whatever is read again behind it.
  return <AttributesForm member={member} known={query.data} onClose={onClose} />;
}

function AttributesForm({
  member,
  known,
  onClose,
}: {
  member: Member;
  known: MemberAttribute[];
  onClose: () => void;
}) {
  const { t } = useTranslation('settings');
  const names = useAttributeNames();
  const save = useSaveMemberAttributes(member.ulid);
  const [drafts, setDrafts] = useState<Draft[]>(() =>
    known
      .filter((attribute) => attribute.source === 'local')
      .map(({ name, values }) => ({
        key: crypto.randomUUID(),
        name,
        text: values.join('\n'),
      })),
  );
  const given = known.filter((attribute) => attribute.source !== 'local');
  const edit = (key: string, patch: Partial<Draft>) => {
    setDrafts(drafts.map((draft) => (draft.key === key ? { ...draft, ...patch } : draft)));
    save.reset();
  };
  const wrong = drafts.some((draft) => !NAME.test(draft.name));
  const twice = new Set(drafts.map((draft) => draft.name)).size < drafts.length;
  // The first one that a directory gives is the one that would be used.
  const covered = (name: string) => given.find((attribute) => attribute.name === name);
  const written = new Set(drafts.map((draft) => draft.name));
  const winner = (attribute: MemberAttribute) =>
    written.has(attribute.name) ? 'local' : covered(attribute.name)!.source;

  return (
    <>
      <div className="min-h-0 space-y-5 overflow-y-auto pr-1 text-sm">
        <section aria-labelledby="attributes-written" className="space-y-3">
          <h3 id="attributes-written" className="font-medium">
            {t('attributes.written')}
          </h3>
          {drafts.length === 0 && (
            <p className="rounded-lg border border-dashed p-3 text-muted-foreground">
              {t('attributes.none')}
            </p>
          )}
          <datalist id="attribute-names">
            {names.data?.map((attribute) => (
              <option key={attribute.name} value={attribute.name} />
            ))}
          </datalist>
          {drafts.map((draft) => {
            const directory = covered(draft.name);
            return (
              <div key={draft.key} className="space-y-2 rounded-lg border p-3">
                <label className="block space-y-1" htmlFor={`${draft.key}-name`}>
                  <span>{t('attributes.name')}</span>
                  <Input
                    id={`${draft.key}-name`}
                    list="attribute-names"
                    autoComplete="off"
                    placeholder="seller_code"
                    aria-invalid={draft.name !== '' && !NAME.test(draft.name)}
                    value={draft.name}
                    onChange={(event) => edit(draft.key, { name: event.target.value })}
                  />
                </label>
                <label className="block space-y-1" htmlFor={`${draft.key}-values`}>
                  <span>{t('attributes.values')}</span>
                  <textarea
                    id={`${draft.key}-values`}
                    className="min-h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    value={draft.text}
                    onChange={(event) => edit(draft.key, { text: event.target.value })}
                  />
                </label>
                {directory && (
                  <p className="break-words rounded-md bg-amber-500/10 p-2 text-xs">
                    {t('attributes.covers', {
                      origin: t(`attributes.origin.${directory.source}`),
                      values: directory.values.join(', '),
                      interpolation: { escapeValue: false },
                    })}
                  </p>
                )}
                {lines(draft.text).length === 0 && (
                  <p className="text-xs text-muted-foreground">{t('attributes.empty')}</p>
                )}
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setDrafts(drafts.filter((other) => other.key !== draft.key));
                    save.reset();
                  }}
                >
                  {t('attributes.remove')}
                </Button>
              </div>
            );
          })}
          <Button
            variant="outline"
            size="sm"
            onClick={() => setDrafts([...drafts, { key: crypto.randomUUID(), name: '', text: '' }])}
          >
            <Plus aria-hidden className="h-4 w-4" />
            {t('attributes.add')}
          </Button>
        </section>
        {given.length > 0 && (
          <section aria-labelledby="attributes-given" className="space-y-2">
            <h3 id="attributes-given" className="font-medium">
              {t('attributes.given')}
            </h3>
            <p className="text-xs text-muted-foreground">{t('attributes.order')}</p>
            <ul className="divide-y rounded-lg border">
              {given.map((attribute) => {
                const used = winner(attribute) === attribute.source;
                return (
                  <li
                    key={`${attribute.source}-${attribute.name}`}
                    className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 p-3"
                  >
                    <span className="min-w-0 break-words">
                      <span className="font-mono text-xs">{attribute.name}</span>:{' '}
                      <span className={used ? undefined : 'text-muted-foreground line-through'}>
                        {attribute.values.join(', ')}
                      </span>
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t(`attributes.origin.${attribute.source}`)} ·{' '}
                      {used
                        ? t('attributes.used')
                        : t('attributes.notUsed', {
                            origin: t(`attributes.origin.${winner(attribute)}`),
                          })}
                    </span>
                  </li>
                );
              })}
            </ul>
          </section>
        )}
        {drafts.length > 0 && (wrong || twice) && (
          <p className="text-xs text-muted-foreground">
            {t(twice && !wrong ? 'attributes.twice' : 'attributes.nameHint')}
          </p>
        )}
        {save.isError && (
          <p role="alert" className="text-destructive">
            {t('attributes.failed')}
          </p>
        )}
      </div>
      <DialogFooter className="shrink-0 border-t pt-4">
        <Button variant="outline" onClick={onClose}>
          {t('rowPolicy.cancel')}
        </Button>
        <Button
          disabled={wrong || twice || save.isPending}
          onClick={() =>
            save.mutate(
              drafts.map(({ name, text }) => ({ name, values: lines(text) })),
              {
                onSuccess: () => {
                  toast.success(t('attributes.saved'));
                  onClose();
                },
              },
            )
          }
        >
          {t(save.isPending ? 'rowPolicy.saving' : 'attributes.save')}
        </Button>
      </DialogFooter>
    </>
  );
}
