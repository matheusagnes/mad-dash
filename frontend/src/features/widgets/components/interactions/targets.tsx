// Where a click leads, of a whole card or of one column.
import { ExternalLink } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { useDashboardList } from '@/features/dashboards/queries';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { useBuilderStore } from '../../builder-store';
import type { DrillConfig } from '../../types';

/** dashboard mode: published-dashboard picker + emitted-key → target-key map. */
export function DashboardTarget({
  drill,
  emitKeys,
  onPatch,
}: {
  drill: DrillConfig | undefined;
  emitKeys: string[];
  onPatch: (partial: Partial<DrillConfig>, coalesce?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const list = useDashboardList('');
  const published = (list.data?.items ?? []).filter((d) => d.publishedAt !== null);
  const target = drill?.target ?? {};
  const params = target.params ?? Object.fromEntries(emitKeys.map((key) => [key, `{{${key}}}`]));

  /** The target filter key currently receiving {{token}} (default: the token). */
  const keyFor = (token: string) =>
    Object.entries(params).find(([, template]) => template === `{{${token}}}`)?.[0] ?? '';

  const setKeyFor = (token: string, key: string) => {
    const next: Record<string, string> = {};
    for (const [k, template] of Object.entries(params)) {
      if (template !== `{{${token}}}`) next[k] = template;
    }
    if (key !== '') next[key] = `{{${token}}}`;
    onPatch({ target: { ...target, params: next } }, `params.${token}`);
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-1.5">
        <Label>{t('interactions.targetDashboard')}</Label>
        <Select
          value={target.dashboard ?? ''}
          onValueChange={(dashboard) =>
            onPatch({
              target: { ...target, dashboard, params: target.params ?? params },
            })
          }
        >
          <SelectTrigger aria-label={t('interactions.targetDashboard')}>
            <SelectValue placeholder={t('interactions.targetPlaceholder')} />
          </SelectTrigger>
          <SelectContent>
            {published.length === 0 && (
              <p className="px-2 py-1.5 text-xs text-muted-foreground">
                {t('interactions.noPublished')}
              </p>
            )}
            {published.map((d) => (
              <SelectItem key={d.ulid} value={d.ulid}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {emitKeys.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <Label>{t('interactions.paramsTitle')}</Label>
          {emitKeys.map((token) => (
            <div key={token} className="flex items-center gap-1.5">
              <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px]">
                {`{{${token}}}`}
              </span>
              <span className="text-xs text-muted-foreground">→</span>
              <Input
                value={keyFor(token)}
                onChange={(e) => setKeyFor(token, e.target.value)}
                onBlur={() => store.endCoalesce()}
                placeholder={token}
                aria-label={t('interactions.paramKeyFor', { token })}
              />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** url mode: template input with {{token}} chips + new-tab toggle. */
export function UrlTarget({
  drill,
  emitKeys,
  onPatch,
}: {
  drill: DrillConfig | undefined;
  emitKeys: string[];
  onPatch: (partial: Partial<DrillConfig>, coalesce?: string) => void;
}) {
  const { t } = useTranslation('builder');
  const store = useBuilderStore();
  const target = drill?.target ?? {};
  const template = target.urlTemplate ?? '';
  const id = useId();

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-url`}>{t('interactions.urlTemplate')}</Label>
        <Input
          id={`${id}-url`}
          value={template}
          onChange={(e) => onPatch({ target: { ...target, urlTemplate: e.target.value } }, 'url')}
          onBlur={() => store.endCoalesce()}
          placeholder="https://example.com/?country={{country}}"
        />
        {emitKeys.length > 0 && (
          <div className="flex flex-wrap gap-1">
            {emitKeys.map((token) => (
              <button
                key={token}
                type="button"
                className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] hover:bg-secondary/70"
                title={t('interactions.insertToken')}
                onClick={() =>
                  onPatch({ target: { ...target, urlTemplate: `${template}{{${token}}}` } })
                }
              >
                {`{{${token}}}`}
              </button>
            ))}
          </div>
        )}
      </div>
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={`${id}-tab`} className="flex items-center gap-1">
          <ExternalLink className="h-3 w-3" /> {t('interactions.newTab')}
        </Label>
        <Switch
          id={`${id}-tab`}
          checked={target.newTab === true}
          onCheckedChange={(newTab) => onPatch({ target: { ...target, newTab } })}
        />
      </div>
    </div>
  );
}
