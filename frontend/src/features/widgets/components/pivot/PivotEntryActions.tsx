import { useRef } from 'react';
import { ArrowDown, ArrowUp, MoreHorizontal, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { useBuilderStore, type PivotZoneId } from '../../builder-store';
import { pivotZoneAccepts } from '../../lib/field-compat';
import type { CatalogItem } from '../../lib/model-fields';

const ZONES: PivotZoneId[] = ['rows', 'cols', 'values'];
export const pivotActionId = (id: string) => `pivot-actions-${id}`;
export const pivotAddId = (zone: PivotZoneId) => `pivot-add-${zone}`;

/** All pointer moves have an explicit keyboard/touch alternative. */
export function PivotEntryActions({
  zone,
  id,
  label,
  item,
}: {
  zone: PivotZoneId;
  id: string;
  label: string;
  item: CatalogItem | null;
}) {
  const { t } = useTranslation('builder');
  const pivot = useBuilderStore((s) => s.draft.pivot);
  const index = pivot[zone].findIndex((entry) => entry.id === id);
  const focusTarget = useRef(pivotActionId(id));
  const accepts = (target: PivotZoneId) => {
    if (!item) return { ok: false as const, reasonKey: 'builder:wells.missingRef' };
    const current = useBuilderStore.getState().draft.pivot;
    return pivotZoneAccepts(target, item, {
      rows: current.rows.filter((entry) => entry.id !== id),
      cols: current.cols.filter((entry) => entry.id !== id),
      values: current.values.filter((entry) => entry.id !== id),
    });
  };
  const reorder = (delta: number) => {
    const store = useBuilderStore.getState();
    const list = store.draft.pivot[zone];
    const from = list.findIndex((entry) => entry.id === id);
    if (from >= 0 && from + delta >= 0 && from + delta < list.length)
      store.reorderPivotZone(zone, from, from + delta);
  };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          id={pivotActionId(id)}
          variant="ghost"
          size="icon"
          className="h-8 w-8 shrink-0"
          aria-label={t('pivot.actions.label', {
            name: label,
            zone: t(`pivot.zones.${zone}`),
            position: index + 1,
            count: pivot[zone].length,
          })}
        >
          <MoreHorizontal aria-hidden className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        className="max-w-[calc(100vw-2rem)]"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          // Moving replaces the row component; focus the same entry in its new zone.
          requestAnimationFrame(() => document.getElementById(focusTarget.current)?.focus());
        }}
      >
        <DropdownMenuItem disabled={index <= 0} onSelect={() => reorder(-1)}>
          <ArrowUp aria-hidden className="mr-2 h-4 w-4" />
          {t('pivot.actions.up')}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={index >= pivot[zone].length - 1} onSelect={() => reorder(1)}>
          <ArrowDown aria-hidden className="mr-2 h-4 w-4" />
          {t('pivot.actions.down')}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {ZONES.filter((target) => target !== zone).map((target) => {
          const verdict = accepts(target);
          return (
            <DropdownMenuItem
              key={target}
              disabled={!verdict.ok}
              className="flex flex-col items-start whitespace-normal"
              onSelect={() => {
                if (accepts(target).ok) useBuilderStore.getState().movePivotEntry(zone, target, id);
              }}
            >
              <span>{t('pivot.actions.moveTo', { zone: t(`pivot.zones.${target}`) })}</span>
              {!verdict.ok && (
                <span className="text-xs">{t(verdict.reasonKey.replace('builder:', ''))}</span>
              )}
            </DropdownMenuItem>
          );
        })}
        <DropdownMenuSeparator />
        <DropdownMenuItem
          onSelect={() => {
            focusTarget.current = pivotAddId(zone);
            const store = useBuilderStore.getState();
            if (zone === 'values') store.removePivotValue(id);
            else store.removePivotAxisField(zone, id);
          }}
        >
          <X aria-hidden className="mr-2 h-4 w-4" />
          {t('wells.remove', { name: label })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
