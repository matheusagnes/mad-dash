import { TriangleAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useLineageImpact } from '../queries';
import { iconFor, typeLabelKey } from '../lib/visuals';
import { nodeId, type LineageCountType } from '../types';

/**
 * The sentence a destructive confirmation is missing: "3 widgets em 2
 * dashboards, 1 assinatura semanal, 1 link público" — with links, before the
 * user commits.
 *
 * Mounted INSIDE an existing delete dialog, which is why it renders nothing at
 * all when there is no impact: a confirmation for an unused object should stay
 * exactly as short as it was. It is also why it fetches lazily (`enabled`):
 * the request only fires once the dialog is actually open.
 */
export function ImpactNotice({
  type,
  ulid,
  open = true,
}: {
  type: LineageCountType;
  ulid: string;
  /** The host dialog's open state — no request until it is true. */
  open?: boolean;
}) {
  const { t } = useTranslation('lineage');
  const query = useLineageImpact(nodeId(type, ulid), open);
  const impact = query.data;

  if (!impact || impact.total === 0) return null;

  return (
    <div
      role="alert"
      data-testid="impact-notice"
      className="flex flex-col gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-left"
    >
      <p className="flex items-start gap-2 text-sm font-medium text-foreground">
        <TriangleAlert aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
        {t('impact.headline', { count: impact.total })}
      </p>

      <ul className="flex flex-col gap-1 pl-6">
        {impact.groups.map((group) => {
          const Icon = iconFor(group.type);
          return (
            <li key={group.type} className="text-sm text-muted-foreground">
              <span className="flex items-center gap-1.5">
                <Icon aria-hidden className="h-3.5 w-3.5 shrink-0" />
                <span className="font-medium text-foreground">{group.count}</span>
                <span>{t(typeLabelKey(group.type, group.count))}</span>
              </span>
              <span className="ml-5 block truncate text-xs">
                {group.items.map((item, index) => (
                  <span key={item.id}>
                    {index > 0 && ', '}
                    {item.href ? (
                      <Link to={item.href} className="hover:underline">
                        {item.name}
                      </Link>
                    ) : (
                      item.name
                    )}
                  </span>
                ))}
                {group.truncated && ` +${group.count - group.items.length}`}
              </span>
            </li>
          );
        })}
      </ul>

      {impact.truncated && <p className="pl-6 text-xs text-muted-foreground">{t('truncated')}</p>}
    </div>
  );
}
