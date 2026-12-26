import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { goTo } from '@/features/connectors/login';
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
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import {
  type MediaFile,
  type Network,
  useBring,
  useDeleteFile,
  useFiles,
  useLogins,
  useNetworks,
  useShelf,
  useStartLogin,
} from './api';
import { Media } from './Media';

/** Choosing a file: the ones that are here, and the ones that the person has in other places. */
export function LibraryDialog({
  customer,
  chosen,
  onChoose,
  onClose,
}: {
  customer: string;
  chosen: string[];
  onChoose: (file: MediaFile) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation('posts');
  const libraries = (useNetworks().data ?? []).filter((one) => one.library);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('media.choose')}</DialogTitle>
          <DialogDescription>{t('media.chooseHint')}</DialogDescription>
        </DialogHeader>
        <Tabs defaultValue="here">
          <TabsList>
            <TabsTrigger value="here">{t('media.here')}</TabsTrigger>
            {libraries.map((one) => (
              <TabsTrigger key={one.name} value={one.name}>
                {one.title}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="here" className="pt-3">
            <Here customer={customer} chosen={chosen} onChoose={onChoose} />
          </TabsContent>
          {libraries.map((one) => (
            <TabsContent key={one.name} value={one.name} className="pt-3">
              <Elsewhere library={one} customer={customer} onChoose={onChoose} />
            </TabsContent>
          ))}
        </Tabs>
      </DialogContent>
    </Dialog>
  );
}

function Here({
  customer,
  chosen,
  onChoose,
}: {
  customer: string;
  chosen: string[];
  onChoose: (file: MediaFile) => void;
}) {
  const { t } = useTranslation('posts');
  const files = useFiles(customer, true);
  const remove = useDeleteFile();
  if (files.isPending) return <Skeleton className="h-40 w-full" />;
  if (files.isError) return <Failed error={files.error} />;
  if (files.data.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('media.empty')}</p>;
  }
  return (
    <>
      {remove.isError && <Failed error={remove.error} />}
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        {files.data.map((file) => {
          const isIn = chosen.includes(file.ulid);
          return (
            <li key={file.ulid} className="flex min-w-0 flex-col gap-1">
              <Media file={file} alt="" className="aspect-square w-full rounded-md border" />
              <p className="truncate text-xs" title={file.name}>
                {file.name}
              </p>
              <div className="flex gap-1">
                <Button
                  size="sm"
                  variant="outline"
                  className="flex-1"
                  disabled={isIn}
                  aria-label={t('media.useNamed', { name: file.name })}
                  onClick={() => onChoose(file)}
                >
                  {t(isIn ? 'media.inUse' : 'media.use')}
                </Button>
                {!isIn && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={remove.isPending}
                    aria-label={t('media.deleteNamed', { name: file.name })}
                    onClick={() => remove.mutate(file.ulid)}
                  >
                    {t('common:delete')}
                  </Button>
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </>
  );
}

function Failed({ error }: { error: unknown }) {
  const { t } = useTranslation('posts');
  return (
    <p role="alert" className="text-sm text-destructive">
      {errorText(error, t('media.failed'))}
    </p>
  );
}

function Elsewhere({
  library,
  customer,
  onChoose,
}: {
  library: Network;
  customer: string;
  onChoose: (file: MediaFile) => void;
}) {
  const { t } = useTranslation('posts');
  const logins = useLogins();
  const login = logins.data?.find((one) => one.service === library.name);
  const start = useStartLogin();
  const id = useId();
  const [typed, setTyped] = useState('');
  const [search, setSearch] = useState('');
  const [pages, setPages] = useState(['']);
  const works = login !== undefined && login.status !== 'reconnect';
  const shelf = useShelf(works ? login.ulid : undefined, search, pages[pages.length - 1]);
  const bring = useBring(login?.ulid ?? '', customer);

  if (logins.isPending) return <Skeleton className="h-40 w-full" />;
  if (logins.isError) return <Failed error={logins.error} />;
  if (!works) {
    return (
      <div className="flex flex-col items-start gap-3 text-sm">
        <p>{t(library.ready ? 'media.signIn' : 'media.noApp', { name: library.title })}</p>
        {start.isError && <Failed error={start.error} />}
        {library.ready ? (
          <>
            <p className="text-muted-foreground">{t('media.signInHint')}</p>
            <Button
              disabled={start.isPending}
              onClick={() =>
                start.mutate(
                  { service: library.name, login: login?.ulid },
                  { onSuccess: ({ url }) => goTo(url) },
                )
              }
            >
              {t('media.connect', { name: library.title })}
            </Button>
          </>
        ) : (
          <Button asChild variant="outline">
            <Link to="/posts/accounts">{t('accounts.nav')}</Link>
          </Button>
        )}
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-3">
      <form
        role="search"
        className="flex gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          setPages(['']);
          setSearch(typed.trim());
        }}
      >
        <Input
          id={id}
          type="search"
          aria-label={t('media.searchIn', { name: library.title })}
          placeholder={t('common:search')}
          value={typed}
          onChange={(event) => setTyped(event.target.value)}
        />
        <Button type="submit" variant="outline">
          {t('common:search')}
        </Button>
      </form>
      {bring.isError && <Failed error={bring.error} />}
      {shelf.isPending && <Skeleton className="h-40 w-full" />}
      {shelf.isError && <Failed error={shelf.error} />}
      {shelf.data?.files.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('media.nothing')}</p>
      )}
      <ul className="divide-y divide-border">
        {shelf.data?.files.map((file) => (
          <li key={file.id} className="flex flex-wrap items-center gap-2 py-2 text-sm">
            <span className="min-w-0 flex-1 basis-40 truncate">{file.name}</span>
            {file.kinds.map((kind) => (
              <Button
                key={kind}
                size="sm"
                variant="outline"
                disabled={bring.isPending}
                aria-label={t(`media.bringNamed.${kind}`, { name: file.name })}
                onClick={() =>
                  bring.mutate({ id: file.id, name: file.name, kind }, { onSuccess: onChoose })
                }
              >
                {t(`media.bring.${kind}`)}
              </Button>
            ))}
          </li>
        ))}
      </ul>
      {bring.isPending && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('media.bringing')}
        </p>
      )}
      <div className="flex justify-between">
        {pages.length > 1 && (
          <Button size="sm" variant="ghost" onClick={() => setPages(pages.slice(0, -1))}>
            {t('common:back')}
          </Button>
        )}
        {shelf.data?.next && (
          <Button
            size="sm"
            variant="ghost"
            className="ml-auto"
            onClick={() => setPages([...pages, shelf.data.next])}
          >
            {t('media.next')}
          </Button>
        )}
      </div>
    </div>
  );
}
