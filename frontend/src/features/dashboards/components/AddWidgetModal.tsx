// "Add widget" modal: the org's widget library (GET /widgets) as a searchable
// multi-select card grid; footer with selection count + batch add. Widgets
// already in the layout are dimmed and unselectable.
import { Check } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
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
import { useOwnWidgets, useWidgetLibrary } from '../queries';
import type { LayoutItem } from '../types';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  dashboard: string;
  layout: LayoutItem[];
  onAdd: (widgetUlids: string[]) => void;
}

export function AddWidgetModal({ open, onOpenChange, dashboard, layout, onAdd }: Props) {
  const { t } = useTranslation('dash');
  const [search, setSearch] = useState('');
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const query = useWidgetLibrary(search, open);
  const own = useOwnWidgets(dashboard, search, open);

  const inLayout = new Set(layout.map((c) => c.widget));
  const widgets = [
    ...(own.data ?? []).map((widget) => ({ ...widget, own: true })),
    ...(query.data ?? []).map((widget) => ({ ...widget, own: false })),
  ];

  const toggle = (ulid: string) => {
    if (inLayout.has(ulid)) return;
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(ulid)) next.delete(ulid);
      else next.add(ulid);
      return next;
    });
  };

  const close = (nextOpen: boolean) => {
    if (!nextOpen) {
      setSelected(new Set());
      setSearch('');
    }
    onOpenChange(nextOpen);
  };

  const addSelected = () => {
    onAdd([...selected]);
    close(false);
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('modal.title')}</DialogTitle>
          <DialogDescription>{t('modal.subtitle')}</DialogDescription>
        </DialogHeader>

        <Input
          placeholder={t('modal.searchPlaceholder')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />

        <div className="grid max-h-80 grid-cols-1 gap-2 overflow-y-auto sm:grid-cols-2">
          {query.isPending &&
            Array.from({ length: 4 }, (_, i) => <Skeleton key={i} className="h-16" />)}
          {!query.isPending && widgets.length === 0 && (
            <p className="col-span-full py-8 text-center text-sm text-muted-foreground">
              {t('modal.empty')}
            </p>
          )}
          {widgets.map((w) => {
            const used = inLayout.has(w.ulid);
            const isSelected = selected.has(w.ulid);
            return (
              <button
                key={w.ulid}
                type="button"
                aria-pressed={isSelected}
                disabled={used}
                className={cn(
                  'flex flex-col gap-1 rounded-lg border p-3 text-left transition-colors',
                  isSelected && 'border-primary bg-accent',
                  used ? 'cursor-default opacity-45' : 'hover:border-primary/60',
                )}
                onClick={() => toggle(w.ulid)}
              >
                <span className="flex items-center gap-2 text-sm font-semibold">
                  <span className="truncate">{w.name}</span>
                  {isSelected && <Check className="h-3.5 w-3.5 shrink-0 text-primary" />}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t(`builder:kinds.${w.kind}`)}
                  {w.own ? ` · ${t('modal.own')}` : ''}
                  {used ? ` · ${t('modal.inUse')}` : ''}
                </span>
              </button>
            );
          })}
        </div>

        <DialogFooter className="items-center sm:justify-between">
          <span className="text-xs text-muted-foreground">
            {t('modal.selected', { count: selected.size })}
          </span>
          <div className="flex gap-2">
            <Button variant="outline" onClick={() => close(false)}>
              {t('common:cancel')}
            </Button>
            <Button disabled={selected.size === 0} onClick={addSelected}>
              {t('modal.add')}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
