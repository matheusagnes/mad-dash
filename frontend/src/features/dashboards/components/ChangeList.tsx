// Read-only rendering of a diffDashboard() result. Shared by the PublishBar
// popover, the PublishModal and the versions compare pane. `names` maps
// widget ulid → display name (fallback: shortened ulid).
import {
  ArrowRightLeft,
  Filter,
  FilterX,
  FolderPlus,
  Folders,
  FolderX,
  Maximize2,
  Move,
  Pencil,
  Plus,
  Trash2,
  Type,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { DashboardChange } from '../lib/diff';

const ICONS: Record<DashboardChange['type'], LucideIcon> = {
  widget_added: Plus,
  widget_removed: Trash2,
  widget_moved: Move,
  widget_resized: Maximize2,
  widget_changed: Pencil,
  text_added: Type,
  text_removed: Trash2,
  text_changed: Pencil,
  tab_added: FolderPlus,
  tab_removed: FolderX,
  tab_renamed: Folders,
  filter_added: Filter,
  filter_removed: FilterX,
  filter_changed: ArrowRightLeft,
  scenarios_changed: Pencil,
};

interface Props {
  changes: DashboardChange[];
  names: Record<string, string>;
}

export function ChangeList({ changes, names }: Props) {
  const { t } = useTranslation('dash');

  if (changes.length === 0) {
    return <p className="py-2 text-sm text-muted-foreground">{t('changes.none')}</p>;
  }

  const nameOf = (ulid: string) => names[ulid] ?? `${ulid.slice(0, 8)}…`;

  const label = (change: DashboardChange): string => {
    switch (change.type) {
      case 'widget_added':
      case 'widget_removed':
      case 'widget_moved':
      case 'widget_resized':
      case 'widget_changed':
        return t(`changes.${change.type}`, { name: nameOf(change.widget) });
      case 'text_added':
      case 'text_removed':
      case 'text_changed':
        // An untitled note has no name to show — fall back to a generic label.
        return t(
          change.title === '' ? `changes.${change.type}_untitled` : `changes.${change.type}`,
          {
            title: change.title,
          },
        );
      case 'tab_added':
      case 'tab_removed':
        return t(`changes.${change.type}`, { title: change.title });
      case 'tab_renamed':
        return t('changes.tab_renamed', { from: change.from, title: change.title });
      case 'filter_changed':
        return change.widget
          ? t('changes.filter_changed_widget', { key: change.key, name: nameOf(change.widget) })
          : t('changes.filter_changed', { key: change.key });
      case 'scenarios_changed':
        return t('changes.scenarios_changed');
      default:
        return t(`changes.${change.type}`, { key: change.key });
    }
  };

  return (
    <ul className="space-y-1" data-testid="change-list">
      {changes.map((change, i) => {
        const Icon = ICONS[change.type];
        return (
          <li key={i} className="flex items-center gap-2 text-sm">
            <Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
            <span className="min-w-0 truncate">{label(change)}</span>
          </li>
        );
      })}
    </ul>
  );
}
