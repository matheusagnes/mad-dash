/** The card that takes the reader to another dashboard or to an address outside. */
import { useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { MAX_TEXT_LENGTH, MAX_TEXT_TITLE } from '../lib/layout';
import { useDashboardList } from '../queries';
import type { TextItem } from '../types';

export type LinkFields = Pick<TextItem, 'title' | 'text' | 'dashboard' | 'url'>;

/** The same rule of the server: https, a host, and nobody's password. */
export function isLink(url: string): boolean {
  if (url.length > 2000 || !URL.canParse(url)) return false;
  const { protocol, host, username, password } = new URL(url);
  return protocol === 'https:' && host !== '' && username === '' && password === '';
}

interface Props {
  /** The dashboard being edited, which a card of its own would only reload. */
  dashUlid: string;
  item?: TextItem;
  onSave: (fields: LinkFields) => void;
  onClose: () => void;
}

export function LinkCardDialog({ dashUlid, item, onSave, onClose }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [title, setTitle] = useState(item?.title ?? '');
  const [text, setText] = useState(item?.text ?? '');
  const [target, setTarget] = useState<'dashboard' | 'url'>(item?.url ? 'url' : 'dashboard');
  const [dashboard, setDashboard] = useState(item?.dashboard ?? '');
  const [url, setUrl] = useState(item?.url ?? '');
  const list = useDashboardList('');
  const others = (list.data?.items ?? []).filter((one) => one.ulid !== dashUlid);
  const isKnown = dashboard === '' || others.some((one) => one.ulid === dashboard);
  const address = url.trim();
  const isWrong = target === 'url' && address !== '' && !isLink(address);
  const isComplete =
    title.trim() !== '' && (target === 'dashboard' ? dashboard !== '' : isLink(address));

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!isComplete) return;
    onSave({
      title: title.trim(),
      text: text.trim(),
      dashboard: target === 'dashboard' ? dashboard : undefined,
      url: target === 'url' ? address : undefined,
    });
    onClose();
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>{t(item ? 'link.edit' : 'link.new')}</DialogTitle>
            <DialogDescription>{t('link.description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-title`}>{t('link.title')}</Label>
            <Input
              id={`${id}-title`}
              value={title}
              maxLength={MAX_TEXT_TITLE}
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-text`}>{t('link.text')}</Label>
            <Input
              id={`${id}-text`}
              value={text}
              maxLength={MAX_TEXT_LENGTH}
              onChange={(e) => setText(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label>{t('link.target')}</Label>
            <Select value={target} onValueChange={(v) => setTarget(v as typeof target)}>
              <SelectTrigger aria-label={t('link.target')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="dashboard">{t('link.toDashboard')}</SelectItem>
                <SelectItem value="url">{t('link.toUrl')}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {target === 'dashboard' ? (
            <div className="flex flex-col gap-1.5">
              <Label>{t('link.dashboard')}</Label>
              <Select value={dashboard} onValueChange={setDashboard}>
                <SelectTrigger aria-label={t('link.dashboard')}>
                  <SelectValue placeholder={t('link.pickDashboard')} />
                </SelectTrigger>
                <SelectContent>
                  {!isKnown && (
                    <SelectItem value={dashboard}>{t('link.unknownDashboard')}</SelectItem>
                  )}
                  {others.map((one) => (
                    <SelectItem key={one.ulid} value={one.ulid}>
                      {one.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">
                {list.isError
                  ? t('link.listFailed')
                  : list.isSuccess && others.length === 0
                    ? t('link.noOther')
                    : t('link.dashboardHint')}
              </p>
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-url`}>{t('link.url')}</Label>
              <Input
                id={`${id}-url`}
                type="url"
                inputMode="url"
                placeholder="https://"
                value={url}
                aria-invalid={isWrong}
                aria-describedby={isWrong ? `${id}-wrong` : undefined}
                onChange={(e) => setUrl(e.target.value)}
              />
              {isWrong && (
                <p id={`${id}-wrong`} className="text-xs text-destructive">
                  {t('link.wrongUrl')}
                </p>
              )}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit" disabled={!isComplete}>
              {t('common:save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
