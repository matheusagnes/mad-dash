/** Where a card of a dashboard takes the reader: another dashboard or an address outside. */
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { useDashboardList } from '../queries';
import type { TextItem } from '../types';

/** The same rule of the server: https, a host, and nobody's password. */
export function isLink(url: string): boolean {
  if (url.length > 2000 || !URL.canParse(url)) return false;
  const { protocol, host, username, password } = new URL(url);
  return protocol === 'https:' && host !== '' && username === '' && password === '';
}

export interface Target {
  kind: 'none' | 'dashboard' | 'url';
  dashboard: string;
  url: string;
}

export function targetOf(item: TextItem | undefined, usual: Target['kind']): Target {
  return {
    kind: item?.url ? 'url' : item?.dashboard ? 'dashboard' : usual,
    dashboard: item?.dashboard ?? '',
    url: item?.url ?? '',
  };
}

export function isComplete({ kind, dashboard, url }: Target): boolean {
  return kind === 'none' || (kind === 'dashboard' ? dashboard !== '' : isLink(url.trim()));
}

/** What goes in the card. */
export function fieldsOf({ kind, dashboard, url }: Target): Pick<TextItem, 'dashboard' | 'url'> {
  return {
    dashboard: kind === 'dashboard' ? dashboard : undefined,
    url: kind === 'url' ? url.trim() : undefined,
  };
}

interface Props {
  /** The dashboard being edited, which a card of its own would only reload. */
  dashUlid: string;
  target: Target;
  /** The card may lead nowhere. */
  isOptional?: boolean;
  onChange: (target: Target) => void;
}

export function LinkTarget({ dashUlid, target, isOptional = false, onChange }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const { kind, dashboard, url } = target;
  const list = useDashboardList('');
  const others = (list.data?.items ?? []).filter((one) => one.ulid !== dashUlid);
  const isKnown = dashboard === '' || others.some((one) => one.ulid === dashboard);
  const isWrong = kind === 'url' && url.trim() !== '' && !isLink(url.trim());

  return (
    <>
      <div className="flex flex-col gap-1.5">
        <Label>{t('link.target')}</Label>
        <Select
          value={kind}
          onValueChange={(next) => onChange({ ...target, kind: next as Target['kind'] })}
        >
          <SelectTrigger aria-label={t('link.target')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {isOptional && <SelectItem value="none">{t('link.toNothing')}</SelectItem>}
            <SelectItem value="dashboard">{t('link.toDashboard')}</SelectItem>
            <SelectItem value="url">{t('link.toUrl')}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      {kind === 'dashboard' && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('link.dashboard')}</Label>
          <Select
            value={dashboard}
            onValueChange={(next) => onChange({ ...target, dashboard: next })}
          >
            <SelectTrigger aria-label={t('link.dashboard')}>
              <SelectValue placeholder={t('link.pickDashboard')} />
            </SelectTrigger>
            <SelectContent>
              {!isKnown && <SelectItem value={dashboard}>{t('link.unknownDashboard')}</SelectItem>}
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
      )}
      {kind === 'url' && (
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
            onChange={(event) => onChange({ ...target, url: event.target.value })}
          />
          {isWrong && (
            <p id={`${id}-wrong`} className="text-xs text-destructive">
              {t('link.wrongUrl')}
            </p>
          )}
        </div>
      )}
    </>
  );
}
