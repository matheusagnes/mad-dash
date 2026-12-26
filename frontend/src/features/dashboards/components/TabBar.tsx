// Dashboard tab bar. Read-only in the view page (plain switching); in the
// editor the ACTIVE tab also carries its own controls — rename in place, an
// icon picker, ◀/▶ reorder, ✕ delete — plus "+ tab" at the end.
//
// The active tab is a filled PILL, so its controls sit OUTSIDE it, as a
// sibling group: inside a dark pill the muted-foreground icon buttons are
// unreadable.
//
// Icons come from shared/icons/TabGlyph, not lucide: the embed and public
// entries render the same bar from the same glyph source, so a published
// dashboard is pixel-identical to the studio and neither entry has to pull an
// icon library.
//
// Reordering is two buttons, not drag-and-drop: with at most 10 tabs the
// keyboard-reachable, test-visible version is strictly better than a second
// dnd surface layered over the canvas that already drags.
//
// Renders NOTHING when there is no explicit tab (`tabs: []` = one implicit
// tab): a legacy dashboard must not grow a chrome row it never asked for.
// The editor passes `allowCreate` so a first tab can still be materialized.
import { ChevronLeft, ChevronRight, Copy, Pencil, Plus, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { TabGlyph } from '@/shared/icons/TabGlyph';
import { TAB_ICONS, type TabIcon } from '@/shared/icons/tab-icons';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { MAX_TAB_TITLE, MAX_TABS } from '../lib/layout';
import type { DashboardTab } from '../types';

interface Props {
  tabs: DashboardTab[];
  activeTabId: string | null;
  onSelect: (tabId: string) => void;
  /** Edit-mode affordances. All optional — omit for the read-only bar. */
  onAdd?: () => void;
  onRename?: (tabId: string, title: string) => void;
  onRemove?: (tabId: string) => void;
  onDuplicate?: (tab: DashboardTab) => void;
  onMove?: (tabId: string, delta: -1 | 1) => void;
  onIcon?: (tabId: string, icon: TabIcon | undefined) => void;
}

const ctrl =
  'grid h-6 w-6 place-items-center rounded [@media(hover:none)]:h-11 [@media(hover:none)]:w-11 text-muted-foreground hover:bg-secondary hover:text-foreground disabled:opacity-30';

export function TabBar({
  tabs,
  activeTabId,
  onSelect,
  onAdd,
  onRename,
  onRemove,
  onDuplicate,
  onMove,
  onIcon,
}: Props) {
  const { t } = useTranslation('dash');
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [draft, setDraft] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (renamingId) inputRef.current?.select();
  }, [renamingId]);

  if (tabs.length === 0 && !onAdd) return null;

  const startRename = (tab: DashboardTab) => {
    setDraft(tab.title);
    setRenamingId(tab.id);
  };

  const commitRename = () => {
    if (renamingId === null) return;
    const title = draft.trim();
    // An empty title would leave an unclickable tab — keep the old one.
    if (title !== '') onRename?.(renamingId, title);
    setRenamingId(null);
  };

  const titleOf = (tab: DashboardTab, index: number) =>
    tab.title.trim() === '' ? t('tabs.fallback', { index: index + 1 }) : tab.title;

  // A list of tabs may hold nothing but tabs, and while it is edited each one
  // has its own buttons beside it.
  const isEdited = onRename !== undefined || onAdd !== undefined;

  return (
    <div
      className="mb-3 flex flex-wrap items-center gap-1"
      role={isEdited ? 'group' : 'tablist'}
      aria-label={t('tabs.label')}
    >
      {tabs.map((tab, index) => {
        const active = tab.id === activeTabId;
        return (
          <div key={tab.id} className="flex items-center gap-0.5">
            {renamingId === tab.id ? (
              <input
                ref={inputRef}
                className="h-7 w-32 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                value={draft}
                maxLength={MAX_TAB_TITLE}
                aria-label={t('tabs.renameLabel')}
                onChange={(e) => setDraft(e.target.value)}
                onBlur={commitRename}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') commitRename();
                  if (e.key === 'Escape') setRenamingId(null);
                }}
              />
            ) : (
              <button
                type="button"
                {...(isEdited
                  ? { 'aria-pressed': active }
                  : { role: 'tab', 'aria-selected': active })}
                className={cn(
                  'flex max-w-48 items-center gap-1.5 truncate rounded-full px-3 py-1.5 text-sm',
                  active
                    ? 'bg-foreground font-semibold text-background'
                    : 'text-muted-foreground hover:bg-secondary hover:text-foreground',
                )}
                onClick={() => onSelect(tab.id)}
                onDoubleClick={onRename ? () => startRename(tab) : undefined}
              >
                <TabGlyph name={tab.icon} size={14} />
                <span className="truncate">{titleOf(tab, index)}</span>
              </button>
            )}

            {/* Sibling group: these must NOT live inside the dark active pill. */}
            {active && renamingId !== tab.id && onRename && (
              <>
                {onIcon && (
                  <Popover>
                    <PopoverTrigger asChild>
                      <button
                        type="button"
                        className={ctrl}
                        title={t('tabs.icon')}
                        aria-label={t('tabs.icon')}
                      >
                        {tab.icon ? (
                          <TabGlyph name={tab.icon} size={13} />
                        ) : (
                          <span aria-hidden="true">◇</span>
                        )}
                      </button>
                    </PopoverTrigger>
                    <PopoverContent align="start" className="w-64">
                      <div className="grid grid-cols-8 gap-1">
                        <button
                          type="button"
                          className={cn(
                            ctrl,
                            'text-xs',
                            !tab.icon && 'bg-secondary text-foreground',
                          )}
                          title={t('tabs.iconNone')}
                          aria-label={t('tabs.iconNone')}
                          onClick={() => onIcon(tab.id, undefined)}
                        >
                          ◇
                        </button>
                        {TAB_ICONS.map((icon) => (
                          <button
                            key={icon}
                            type="button"
                            className={cn(
                              ctrl,
                              tab.icon === icon && 'bg-secondary text-foreground',
                            )}
                            title={icon}
                            aria-label={icon}
                            onClick={() => onIcon(tab.id, icon)}
                          >
                            <TabGlyph name={icon} size={14} />
                          </button>
                        ))}
                      </div>
                    </PopoverContent>
                  </Popover>
                )}
                <button
                  type="button"
                  className={ctrl}
                  title={t('tabs.moveLeft')}
                  aria-label={t('tabs.moveLeft')}
                  disabled={index === 0}
                  onClick={() => onMove?.(tab.id, -1)}
                >
                  <ChevronLeft className="h-3 w-3" />
                </button>
                <button
                  type="button"
                  className={ctrl}
                  title={t('tabs.moveRight')}
                  aria-label={t('tabs.moveRight')}
                  disabled={index === tabs.length - 1}
                  onClick={() => onMove?.(tab.id, 1)}
                >
                  <ChevronRight className="h-3 w-3" />
                </button>
                <button
                  type="button"
                  className={ctrl}
                  title={t('tabs.rename')}
                  aria-label={t('tabs.rename')}
                  onClick={() => startRename(tab)}
                >
                  <Pencil className="h-3 w-3" />
                </button>
                {onDuplicate && (
                  <button
                    type="button"
                    className={ctrl}
                    title={t('tabs.duplicate')}
                    aria-label={t('tabs.duplicate')}
                    disabled={tabs.length >= MAX_TABS}
                    onClick={() => onDuplicate(tab)}
                  >
                    <Copy className="h-3 w-3" />
                  </button>
                )}
                <button
                  type="button"
                  className={cn(ctrl, 'hover:text-destructive')}
                  title={t('tabs.remove')}
                  aria-label={t('tabs.remove')}
                  disabled={tabs.length <= 1}
                  onClick={() => onRemove?.(tab.id)}
                >
                  <X className="h-3 w-3" />
                </button>
              </>
            )}
          </div>
        );
      })}

      {onAdd && tabs.length < MAX_TABS && (
        <button
          type="button"
          className="ml-1 flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium text-muted-foreground hover:bg-secondary hover:text-foreground"
          onClick={onAdd}
        >
          <Plus className="h-3 w-3" />
          {t('tabs.add')}
        </button>
      )}
    </div>
  );
}
